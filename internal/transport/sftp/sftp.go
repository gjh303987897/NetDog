package sftp

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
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
	ssh  *ssh.Client
	sftp *sftp.Client
}

// Dial opens SFTP for a host.
func Dial(ctx context.Context, host domain.Host, knownHostsPath string, verify bool) (*Client, error) {
	return DialWithApproval(ctx, host, knownHostsPath, verify, nil)
}

// DialWithApproval opens SFTP and asks approve about unknown host keys.
func DialWithApproval(ctx context.Context, host domain.Host, knownHostsPath string, verify bool, approve sshtransport.HostKeyApprover) (*Client, error) {
	sshClient, err := sshtransport.DialClientWithApproval(ctx, host, knownHostsPath, verify, approve)
	if err != nil {
		return nil, err
	}
	client, err := sftp.NewClient(sshClient)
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

// Close releases SFTP and SSH.
func (c *Client) Close() error {
	_ = c.sftp.Close()
	if c.ssh != nil {
		return c.ssh.Close()
	}
	return nil
}
