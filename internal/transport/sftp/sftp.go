package sftp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"netcatty/internal/domain"
	sshtransport "netcatty/internal/transport/ssh"
)

// Entry is one remote directory entry.
type Entry struct {
	Name    string
	Path    string
	Dir     bool
	Size    int64
	Mode    os.FileMode
	ModTime time.Time
}

// Client owns an SSH client and SFTP channel.
type Client struct {
	ssh       *ssh.Client
	sftp      *sftp.Client
	closeOnce sync.Once
	closeErr  error
}

// Dial opens SFTP for a host.
func Dial(ctx context.Context, host domain.Host, knownHostsPath string, verify bool) (*Client, error) {
	return DialWithApproval(ctx, host, knownHostsPath, verify, nil)
}

// DialWithApproval opens SFTP and asks approve about unknown host keys.
func DialWithApproval(ctx context.Context, host domain.Host, knownHostsPath string, verify bool, approve sshtransport.HostKeyApprover) (*Client, error) {
	return DialRouteWithApproval(ctx, []domain.Host{host}, knownHostsPath, verify, approve)
}

// DialRouteWithApproval opens SFTP through a resolved SSH jump route.
func DialRouteWithApproval(ctx context.Context, route []domain.Host, knownHostsPath string, verify bool, approve sshtransport.HostKeyApprover) (*Client, error) {
	sshClient, err := sshtransport.DialClientRouteWithApproval(ctx, route, knownHostsPath, verify, approve)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = sshClient.Close() })
	client, err := sftp.NewClient(sshClient)
	stop()
	if err == nil && ctx.Err() != nil {
		_ = client.Close()
		err = ctx.Err()
	}
	if err != nil {
		sshClient.Close()
		return nil, fmt.Errorf("start sftp: %w", err)
	}
	return &Client{ssh: sshClient, sftp: client}, nil
}

// Home returns the remote default directory.
func (c *Client) Home() (string, error) {
	return c.sftp.Getwd()
}

// List reads a remote directory, directories first.
func (c *Client) List(dir string) ([]Entry, error) {
	infos, err := c.sftp.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(infos))
	for _, info := range infos {
		out = append(out, Entry{
			Name:    info.Name(),
			Path:    path.Join(dir, info.Name()),
			Dir:     info.IsDir(),
			Size:    info.Size(),
			Mode:    info.Mode(),
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Read reads up to limit bytes from a remote file.
func (c *Client) Read(remotePath string, limit int64) ([]byte, error) {
	file, err := c.sftp.Open(remotePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit))
}

// Write replaces a remote file.
func (c *Client) Write(remotePath string, data []byte) error {
	file, err := c.sftp.Create(remotePath)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// Exists reports whether a remote path exists.
func (c *Client) Exists(remotePath string) bool {
	_, err := c.sftp.Stat(remotePath)
	return err == nil
}

// StatSize returns a remote file size.
func (c *Client) StatSize(remotePath string) (int64, error) {
	info, err := c.sftp.Stat(remotePath)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// MkdirAll creates a remote directory tree.
func (c *Client) MkdirAll(remotePath string) error {
	return c.sftp.MkdirAll(remotePath)
}

// File manager operations use protocol requests, never shell commands.
func (c *Client) Stat(name string) (os.FileInfo, error)  { return c.sftp.Stat(name) }
func (c *Client) Lstat(name string) (os.FileInfo, error) { return c.sftp.Lstat(name) }
func (c *Client) RealPath(name string) (string, error)   { return c.sftp.RealPath(name) }
func (c *Client) Mkdir(name string) error                { return c.sftp.Mkdir(name) }
func (c *Client) Rename(old, name string) error          { return c.sftp.Rename(old, name) }
func (c *Client) Remove(name string, directory bool) error {
	if directory {
		return c.sftp.RemoveDirectory(name)
	}
	return c.sftp.Remove(name)
}
func (c *Client) Open(name string) (io.ReadCloser, error) { return c.sftp.Open(name) }
func (c *Client) CreateExclusive(name string, mode os.FileMode) (io.WriteCloser, error) {
	file, err := c.sftp.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY)
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(mode.Perm()); err != nil {
		_ = file.Close()
		_ = c.sftp.Remove(name)
		return nil, err
	}
	return file, nil
}

// OpenUpload opens a remote file for writing at offset.
func (c *Client) OpenUpload(remotePath string, offset int64) (io.WriteCloser, error) {
	flags := os.O_WRONLY | os.O_CREATE
	if offset == 0 {
		flags |= os.O_TRUNC
	}
	file, err := c.sftp.OpenFile(remotePath, flags)
	if err != nil {
		return nil, err
	}
	if offset > 0 {
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			file.Close()
			return nil, err
		}
	}
	return file, nil
}

// OpenDownload opens a remote file for reading at offset.
func (c *Client) OpenDownload(remotePath string, offset int64) (io.ReadCloser, error) {
	file, err := c.sftp.Open(remotePath)
	if err != nil {
		return nil, err
	}
	if offset > 0 {
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			file.Close()
			return nil, err
		}
	}
	return file, nil
}

// Walk calls fn for every remote entry under root.
func (c *Client) Walk(root string, fn func(Entry) error) error {
	walker := c.sftp.Walk(root)
	for walker.Step() {
		if err := walker.Err(); err != nil {
			return err
		}
		remotePath := walker.Path()
		if remotePath == root {
			continue
		}
		info := walker.Stat()
		if err := fn(Entry{
			Name: info.Name(), Path: remotePath, Dir: info.IsDir(), Size: info.Size(), Mode: info.Mode(), ModTime: info.ModTime(),
		}); err != nil {
			return err
		}
	}
	return nil
}

// Close releases SFTP and SSH.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		if c.ssh != nil {
			_ = c.ssh.Close()
		}
		c.closeErr = c.sftp.Close()
	})
	return c.closeErr
}

func ConnectionLost(err error) bool {
	return errors.Is(err, sftp.ErrSSHFxConnectionLost) || errors.Is(err, sftp.ErrSSHFxNoConnection)
}

// OpenTransferStage creates a unique private part file or resumes one already
// checked by the transfer queue. A missing part is never silently recreated.
func (c *Client) OpenTransferStage(name string, offset int64, create bool) (io.WriteCloser, error) {
	if create {
		return c.CreateExclusive(name, 0o600)
	}
	file, err := c.sftp.OpenFile(name, os.O_WRONLY)
	if err != nil {
		return nil, err
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// PublishTransfer uses the no-replace variant of SFTP rename. OpenSSH's
// posix-rename extension intentionally has different overwrite semantics.
func (c *Client) PublishTransfer(from, to string) error {
	return c.sftp.Rename(from, to)
}
