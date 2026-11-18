// Package filemanager implements Netcatty's built-in terminal file manager.
// It does not execute commands or load plugins on the desktop or SSH target.
package filemanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"netcatty/internal/domain"
	sftptransport "netcatty/internal/transport/sftp"
	cloudstorage "netcatty/internal/transport/storage"
)

const PreviewLimit = 256 << 10

// FS wraps local file access or owns a dedicated remote file connection.
// Closing it never closes the terminal's SSH transport.
type FS struct {
	remote   *sftptransport.Client
	cloud    cloudstorage.Client
	cloudCtx context.Context
	once     sync.Once
}

func Local() *FS                              { return &FS{} }
func Remote(client *sftptransport.Client) *FS { return &FS{remote: client} }
func Cloud(ctx context.Context, client cloudstorage.Client) *FS {
	return &FS{cloud: client, cloudCtx: ctx}
}
func (f *FS) IsRemote() bool { return f.remote != nil || f.cloud != nil }
func (f *FS) Close() error {
	f.once.Do(func() {
		if f.cloud != nil {
			f.cloud.Close()
		}
		if f.remote != nil {
			_ = f.remote.Close()
		}
	})
	return nil
}
func (f *FS) Home() (string, error) {
	if f.cloud != nil {
		return "/", nil
	}
	if f.remote != nil {
		home, err := f.remote.Home()
		if remoteDrive(home) {
			home = cleanRemote(strings.ReplaceAll(home, `\`, "/"))
		}
		return home, err
	}
	return os.UserHomeDir()
}
func (f *FS) Join(base, name string) string {
	if f.cloud != nil {
		return strings.TrimRight(base, "/") + "/" + name
	}
	if f.remote != nil {
		return cleanRemote(base + "/" + name)
	}
	return filepath.Join(base, name)
}
func (f *FS) Parent(name string) string {
	if f.cloud != nil {
		return strings.TrimRight(path.Dir(strings.TrimSuffix(name, "/")), "/") + "/"
	}
	if f.remote != nil {
		parent := path.Dir(name)
		if remoteDrive(parent) && strings.HasSuffix(parent, ":") {
			parent += "/"
		}
		return parent
	}
	return filepath.Dir(name)
}
func (f *FS) Base(name string) string {
	if f.cloud != nil {
		return path.Base(name)
	}
	if f.remote != nil {
		return path.Base(name)
	}
	return filepath.Base(name)
}
func (f *FS) Resolve(base, name string) (string, error) {
	if f.cloud != nil {
		if !strings.HasPrefix(name, "/") {
			name = f.Join(base, name)
		}
		for _, part := range strings.Split(name, "/") {
			if part == "." || part == ".." {
				return "", os.ErrInvalid
			}
		}
		return name, nil
	}
	if name == "~" || strings.HasPrefix(name, "~/") || (!f.IsRemote() && strings.HasPrefix(name, `~\`)) {
		home, err := f.Home()
		if err != nil {
			return "", err
		}
		return f.Join(home, strings.TrimLeft(name[1:], `/\`)), nil
	}
	if f.remote != nil {
		if remoteDrive(base) {
			name = strings.ReplaceAll(name, `\`, "/")
			if remoteDrive(name) && len(name) > 2 && name[2] == '/' {
				if strings.HasPrefix(base, "/") && !strings.HasPrefix(name, "/") {
					name = "/" + name
				}
				return cleanRemote(name), nil
			}
		}
		if path.IsAbs(name) {
			return cleanRemote(name), nil
		}
		return f.Join(base, name), nil
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(base, name)
	}
	return filepath.Abs(name)
}

func remoteDrive(name string) bool {
	name = strings.TrimPrefix(name, "/")
	return len(name) >= 2 && ((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= 'a' && name[0] <= 'z')) && name[1] == ':'
}
func cleanRemote(name string) string {
	if remoteDrive(name) {
		colon := strings.IndexByte(name, ':')
		if tail := name[colon+1:]; strings.HasPrefix(tail, "/") {
			return name[:colon+1] + path.Clean(tail)
		}
	}
	return path.Clean(name)
}
func (f *FS) Stat(name string) (os.FileInfo, error) {
	if f.cloud != nil {
		return f.cloud.Stat(f.cloudCtx, name)
	}
	if f.remote != nil {
		return f.remote.Stat(name)
	}
	return os.Stat(name)
}
func (f *FS) Lstat(name string) (os.FileInfo, error) {
	if f.cloud != nil {
		return f.cloud.Stat(f.cloudCtx, name)
	}
	if f.remote != nil {
		return f.remote.Lstat(name)
	}
	return os.Lstat(name)
}
func (f *FS) List(name string) ([]domain.FileEntry, error) {
	if f.cloud != nil {
		return f.cloud.List(f.cloudCtx, name)
	}
	if f.remote != nil {
		entries, err := f.remote.List(name)
		out := make([]domain.FileEntry, 0, len(entries))
		for _, e := range entries {
			if e.Name == "" || e.Name == "." || e.Name == ".." || strings.ContainsRune(e.Name, '/') {
				continue
			}
			out = append(out, domain.FileEntry{Name: e.Name, Path: e.Path, Mode: e.Mode, Size: e.Size, Modified: e.ModTime})
		}
		return out, err
	}
	entries, err := os.ReadDir(name)
	if err != nil {
		return nil, err
	}
	out := make([]domain.FileEntry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			// A disappearing or unreadable entry must not hide its neighbors.
			out = append(out, domain.FileEntry{Name: e.Name(), Path: filepath.Join(name, e.Name()), Mode: e.Type()})
			continue
		}
		out = append(out, domain.FileEntry{Name: e.Name(), Path: filepath.Join(name, e.Name()), Mode: info.Mode(), Size: info.Size(), Modified: info.ModTime()})
	}
	return out, nil
}
func (f *FS) Mkdir(name string) error {
	if f.cloud != nil {
		return os.ErrInvalid
	}
	if f.remote != nil {
		return f.remote.Mkdir(name)
	}
	return os.Mkdir(name, 0o755)
}
func (f *FS) Rename(old, name string) error {
	if f.cloud != nil {
		return os.ErrInvalid
	}
	if old == name {
		return nil
	}
	if _, err := f.Lstat(name); err == nil {
		return fmt.Errorf("%s: %w", name, os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if f.remote != nil {
		// Standard SFTP rename refuses existing destinations.
		return f.remote.Rename(old, name)
	}
	return renameExclusive(old, name)
}
func (f *FS) Open(name string) (io.ReadCloser, error) {
	return f.openContext(f.cloudCtx, name)
}

func (f *FS) openContext(ctx context.Context, name string) (io.ReadCloser, error) {
	if f.cloud != nil {
		return f.cloud.Open(ctx, name)
	}
	if f.remote != nil {
		return f.remote.Open(name)
	}
	return os.Open(name)
}
func (f *FS) Create(name string, mode os.FileMode) (io.WriteCloser, error) {
	if f.cloud != nil {
		return nil, os.ErrInvalid
	}
	if f.remote != nil {
		return f.remote.CreateExclusive(name, mode)
	}
	return os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
}
func (f *FS) remove(name string, directory bool) error {
	if f.cloud != nil {
		return os.ErrInvalid
	}
	if f.remote != nil {
		return f.remote.Remove(name, directory)
	}
	return os.Remove(name)
}

// Remove walks with Lstat: deleting a symlink never follows it outside the tree.
func (f *FS) Remove(ctx context.Context, name string) error {
	return f.removeTree(ctx, name, 0)
}
func (f *FS) removeTree(ctx context.Context, name string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > 128 || f.Parent(name) == name {
		return fmt.Errorf("refusing to remove a filesystem root or excessively deep tree")
	}
	info, err := f.Lstat(name)
	if err != nil {
		return err
	}
	if info.IsDir() {
		entries, err := f.List(name)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := f.removeTree(ctx, e.Path, depth+1); err != nil {
				return err
			}
		}
	}
	return f.remove(name, info.IsDir())
}

// Copy streams data and refuses collisions, special files and symlink traversal.
// On failure an incomplete destination may remain; it is never silently retried.
func Copy(ctx context.Context, src *FS, from string, dst *FS, to string) error {
	if src == dst || (!src.IsRemote() && !dst.IsRemote()) {
		source, err := src.realPath(from)
		if err != nil {
			return err
		}
		parent, err := dst.realPath(dst.Parent(to))
		if err != nil {
			return err
		}
		destination := dst.Join(parent, dst.Base(to))
		separator := "/"
		if !src.IsRemote() {
			separator = string(filepath.Separator)
			if runtime.GOOS == "windows" {
				source, destination = strings.ToLower(source), strings.ToLower(destination)
			}
		}
		if source == destination || strings.HasPrefix(destination, strings.TrimRight(source, separator)+separator) {
			return fmt.Errorf("cannot copy an item into itself")
		}
	}
	return copyTree(ctx, src, from, dst, to, 0)
}
func (f *FS) realPath(name string) (string, error) {
	if f.cloud != nil {
		return name, nil
	}
	if f.remote != nil {
		name, err := f.remote.RealPath(name)
		if remoteDrive(name) {
			name = cleanRemote(strings.ReplaceAll(name, `\`, "/"))
		}
		return name, err
	}
	return filepath.EvalSymlinks(name)
}
func copyTree(ctx context.Context, src *FS, from string, dst *FS, to string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > 128 {
		return fmt.Errorf("directory tree is too deep")
	}
	info, err := src.Lstat(from)
	if err != nil {
		return err
	}
	switch {
	case info.IsDir():
		if err := dst.Mkdir(to); err != nil {
			return err
		}
		entries, err := src.List(from)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !dst.IsRemote() && !domain.ValidFileName(entry.Name) {
				return fmt.Errorf("file name cannot be used on the local platform: %s", entry.Name)
			}
			if err := copyTree(ctx, src, entry.Path, dst, dst.Join(to, entry.Name), depth+1); err != nil {
				return err
			}
		}
		return nil
	case !info.Mode().IsRegular():
		return fmt.Errorf("copying symbolic links and special files is not supported: %s", from)
	default:
		in, err := src.openContext(ctx, from)
		if err != nil {
			return err
		}
		defer in.Close()
		if dst.cloud != nil {
			seeker, ok := in.(io.ReadSeeker)
			if !ok || src.IsRemote() {
				return errors.New("Storage uploads require a local file.")
			}
			return dst.cloud.Upload(ctx, to, seeker, info.Size())
		}
		if src.cloud != nil && !dst.IsRemote() {
			return saveCloudDownload(ctx, in, to)
		}
		out, err := dst.Create(to, info.Mode())
		if err != nil {
			return err
		}
		_, err = io.Copy(out, &contextReader{ctx: ctx, reader: in})
		closeErr := out.Close()
		return errors.Join(err, closeErr)
	}
}

// Keep a cancelled or failed transfer out of the user's destination filename.
func saveCloudDownload(ctx context.Context, src io.Reader, destination string) error {
	out, err := os.CreateTemp(filepath.Dir(destination), ".netcatty-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, copyErr := io.Copy(out, &contextReader{ctx: ctx, reader: src})
	if err := errors.Join(copyErr, out.Close(), ctx.Err()); err != nil {
		return err
	}
	return renameExclusive(out.Name(), destination)
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// Preview only reads regular files, including a bounded text prefix of big files.
func (f *FS) Preview(ctx context.Context, name string) (string, error) {
	info, err := f.Lstat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("preview requires a regular text file")
	}
	text, _, err := f.previewText(ctx, name)
	return text, err
}

// OpenExternal stages remote files privately. Successful copies outlive the TUI
// so desktop viewers can open them asynchronously; edits are not uploaded.
func (f *FS) OpenExternal(ctx context.Context, name, cache string, open func(string) error) error {
	info, err := f.Stat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("only regular files can be opened externally")
	}
	if !f.IsRemote() {
		return open(name)
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(cache, "open-")
	if err != nil {
		return err
	}
	// Strip both separator styles, even for an unusual remote filename.
	base := filepath.Base(strings.ReplaceAll(f.Base(name), `\`, "/"))
	if base == "." || base == ".." || base == "" {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("invalid file name")
	}
	local := filepath.Join(dir, base)
	in, err := f.Open(name)
	if err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = io.Copy(out, &contextReader{ctx, in})
		err = errors.Join(err, out.Close())
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = open(local)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
	}
	return err
}

// CleanOpenCache retains recent copies and only removes our old directories.
func CleanOpenCache(cache string, now time.Time) {
	entries, _ := os.ReadDir(cache)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "open-") {
			continue
		}
		if info, err := entry.Info(); err == nil && now.Sub(info.ModTime()) > 7*24*time.Hour {
			_ = os.RemoveAll(filepath.Join(cache, entry.Name()))
		}
	}
}
