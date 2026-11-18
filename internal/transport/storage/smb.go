package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	smb2 "github.com/hirochachacha/go-smb2/v2"
	"github.com/hirochachacha/go-smb2/v2/auth"
	"github.com/hirochachacha/go-smb2/v2/x/wire"

	"netcatty/internal/domain"
)

type smbStorage struct {
	session *smb2.Session
	share   *smb2.Share
}

func newSMB(ctx context.Context, connection domain.StorageConnection) (*smbStorage, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	port, _ := strconv.Atoi(connection.SMBPort)
	credentials := auth.NTLMCredential{User: connection.Username, Password: connection.Password}
	if connection.SMBDomain != "" {
		credentials.Domain = &connection.SMBDomain
	}
	dialer := smb2.Dialer{
		Credentials: credentials, TransportDialer: smb2.TCPDialer{Port: port}, RequireMessageSigning: true,
	}
	session, err := dialer.Dial(ctx, connection.SMBHost)
	if err != nil {
		return nil, fmt.Errorf("SMB sign-in failed: %w", err)
	}
	// A server may not complete TREE_CONNECT even after cancellation.
	stop := context.AfterFunc(ctx, func() { _ = session.Abort() })
	share, err := session.Mount(ctx, connection.SMBShare)
	if !stop() || err != nil {
		_ = session.Abort()
		if err == nil {
			err = ctx.Err()
		}
		return nil, fmt.Errorf("Could not open the SMB share: %w", err)
	}
	return &smbStorage{session: session, share: share}, nil
}

func (s *smbStorage) Close() { _ = s.session.Abort() }

func smbPath(name string) (string, error) {
	if name == "/" {
		return "", nil
	}
	relative, ok := strings.CutPrefix(name, "/")
	relative = strings.TrimSuffix(relative, "/")
	if !ok {
		return "", os.ErrInvalid
	}
	for _, part := range strings.Split(relative, "/") {
		if !domain.ValidSMBPathComponent(part) {
			return "", os.ErrInvalid
		}
	}
	return strings.ReplaceAll(relative, "/", `\`), nil
}

func (s *smbStorage) List(ctx context.Context, directory string) ([]domain.FileEntry, error) {
	name, err := smbPath(directory)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	items, err := s.share.ReadDir(ctx, name)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSuffix(directory, "/") + "/"
	entries := make([]domain.FileEntry, 0, len(items))
	for _, item := range items {
		if !domain.ValidSMBPathComponent(item.Name()) || !(item.Mode().IsRegular() || item.IsDir()) {
			continue
		}
		path := prefix + item.Name()
		if item.IsDir() {
			path += "/"
		}
		entries = append(entries, domain.FileEntry{Name: item.Name(), Path: path, Mode: item.Mode(), Size: item.Size(), Modified: item.ModTime()})
	}
	return entries, nil
}

func (s *smbStorage) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	path, err := smbPath(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()
	return s.share.Lstat(ctx, path)
}

func (s *smbStorage) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	path, err := smbPath(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	file, err := s.share.Open(ctx, path)
	if err != nil {
		cancel()
		return nil, err
	}
	return &smbFile{ctx: ctx, cancel: cancel, file: file}, nil
}

func (s *smbStorage) Upload(ctx context.Context, name string, body io.ReadSeeker, size int64) (err error) {
	path, err := smbPath(name)
	if err != nil || path == "" || size < 0 {
		return os.ErrInvalid
	}
	// Stage beside the destination, so a canceled transfer never publishes
	// a partial file under the requested name.
	temp := path[:strings.LastIndexByte(path, '\\')+1] + ".netcatty-upload-" + rand.Text()
	file, err := s.share.OpenFile(ctx, temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if cleanupErr := s.share.Remove(cleanupCtx, temp); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
				err = errors.Join(err, cleanupErr)
			}
		}
	}()
	written, copyErr := io.Copy(smbWriter{ctx, file}, io.LimitReader(body, size))
	if copyErr == nil && written != size {
		copyErr = io.ErrUnexpectedEOF
	}
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	closeErr := file.Close(closeCtx)
	cancel()
	if err := errors.Join(copyErr, closeErr, ctx.Err()); err != nil {
		return err
	}

	// Share.Rename replaces an existing file. Publish with an exclusive
	// rename so other clients cannot race a separate existence check.
	rename := &wire.FileRenameInformationType2Encoder{FileName: path}
	result, err := s.share.Request().
		Create(temp, wire.DELETE, wire.FILE_OPEN, wire.FILE_OPEN_REPARSE_POINT, wire.FILE_ATTRIBUTE_NORMAL).
		SetInfo(wire.SMB2_0_INFO_FILE, wire.FileRenameInformation, 0, rename).
		Close().Do(ctx)
	if err != nil {
		return err
	}
	result.Close()
	return nil
}

type smbWriter struct {
	ctx  context.Context
	file *smb2.File
}

func (f smbWriter) Write(p []byte) (int, error) { return f.file.Write(f.ctx, p) }

type smbFile struct {
	ctx       context.Context
	cancel    context.CancelFunc
	file      *smb2.File
	closeOnce sync.Once
	closeErr  error
}

func (f *smbFile) Read(p []byte) (int, error) { return f.file.Read(f.ctx, p) }
func (f *smbFile) ReadAt(p []byte, offset int64) (int, error) {
	return f.file.ReadAt(f.ctx, p, offset)
}
func (f *smbFile) Seek(offset int64, whence int) (int64, error) {
	return f.file.Seek(f.ctx, offset, whence)
}
func (f *smbFile) Close() error {
	f.closeOnce.Do(func() {
		f.cancel()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(f.ctx), 3*time.Second)
		defer cancel()
		f.closeErr = f.file.Close(ctx)
	})
	return f.closeErr
}
