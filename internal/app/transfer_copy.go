package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"netdog/internal/domain"
	sftptransport "netdog/internal/transport/sftp"
)

var (
	errDestinationExists = errors.New("transfer destination already exists")
	errSourceChanged     = errors.New("Transfer source changed. Start a new transfer to copy the current file.")
)

const resumeProbe = 32 << 10

type copyFileSystem struct {
	stat       func(string) (os.FileInfo, error)
	read       func(string, int64) (io.ReadCloser, error)
	writeStage func(string, int64, bool) (io.WriteCloser, error)
	mkdir      func(string) error
	publish    func(string, string) error
	remove     func(string) error
	dir        func(string) string
	join       func(...string) string
}

func localTransferFiles(root *os.Root) copyFileSystem {
	stat, open, openFile, mkdirAll, link, remove := os.Lstat, os.Open, os.OpenFile, os.MkdirAll, os.Link, os.Remove
	if root != nil {
		stat, open, openFile, mkdirAll, link, remove = root.Lstat, root.Open, root.OpenFile, root.MkdirAll, root.Link, root.Remove
	}
	return copyFileSystem{
		stat: stat,
		read: func(name string, offset int64) (io.ReadCloser, error) {
			file, err := open(name)
			if err != nil {
				return nil, err
			}
			if _, err := file.Seek(offset, io.SeekStart); err != nil {
				_ = file.Close()
				return nil, err
			}
			return file, nil
		},
		writeStage: func(name string, offset int64, create bool) (io.WriteCloser, error) {
			flags := os.O_WRONLY
			if create {
				flags |= os.O_CREATE | os.O_EXCL
			}
			file, err := openFile(name, flags, 0o600)
			if err != nil {
				return nil, err
			}
			if _, err := file.Seek(offset, io.SeekStart); err != nil {
				_ = file.Close()
				return nil, err
			}
			return file, nil
		},
		mkdir:   func(name string) error { return mkdirAll(name, 0o755) },
		publish: link, remove: remove, dir: filepath.Dir, join: filepath.Join,
	}
}

func remoteTransferFiles(client *sftptransport.Client) copyFileSystem {
	return copyFileSystem{
		stat: client.Lstat, read: client.OpenDownload, writeStage: client.OpenTransferStage,
		mkdir: client.MkdirAll, publish: client.PublishTransfer, remove: func(name string) error { return client.Remove(name, false) },
		dir: path.Dir, join: path.Join,
	}
}

func (a *App) copyTask(ctx context.Context, task domain.Transfer, route transferRoute, remote *sftptransport.Client, activity func()) error {
	localFiles, remoteFiles := localTransferFiles(nil), remoteTransferFiles(remote)
	from, to, source, target := localFiles, remoteFiles, task.LocalPath, task.RemotePath
	if task.Direction == domain.TransferDownload {
		from, to, source, target = remoteFiles, localFiles, task.RemotePath, task.LocalPath
	}
	if task.MobileFile && task.Direction == domain.TransferDownload {
		if route.scratch == "" || !domain.ValidFileName(task.ID) || !domain.ValidFileName(task.Label()) {
			return errors.New("transfer storage is unavailable")
		}
		target = filepath.Join(route.scratch, task.ID, task.Label())
	}
	if task.Direction == domain.TransferDownload && task.DownloadRoot != "" && !task.MobileFile {
		root, err := os.OpenRoot(task.DownloadRoot)
		if err != nil {
			return err
		}
		defer root.Close()
		target, err = filepath.Rel(task.DownloadRoot, target)
		if err != nil {
			return err
		}
		to = localTransferFiles(root)
	}
	if task.Alternate {
		target = alternateTransferPath(target, task.ID)
	}
	if _, err := to.stat(target); err == nil {
		return errDestinationExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	info, err := from.stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("Only regular files can be transferred.")
	}
	if err := a.rememberTransferSource(task.ID, info); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := to.mkdir(to.dir(target)); err != nil {
		return err
	}
	stage := to.join(to.dir(target), transferPartPrefix+task.ID)
	create, offset, err := transferOffset(from, to, source, stage, info.Size())
	if err != nil {
		return err
	}
	if create && task.SourceSize != nil {
		legacy := to.join(to.dir(target), legacyTransferPartPrefix+task.ID)
		legacyMissing, legacyOffset, err := transferOffset(from, to, source, legacy, info.Size())
		if err != nil {
			return err
		}
		if !legacyMissing {
			stage, create, offset = legacy, false, legacyOffset
		}
	}
	update := func(done int64) {
		activity()
		a.updateTransferBytes(task.ID, done)
	}
	update(offset)
	if err := copyToStage(ctx, from, to, source, stage, create, offset, info.Size(), update); err != nil {
		return err
	}
	current, err := from.stat(source)
	if err != nil {
		return err
	}
	if !sameTransferSource(info, current) {
		return errSourceChanged
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := to.publish(stage, target); err != nil {
		if _, statErr := to.stat(target); errors.Is(err, os.ErrExist) || statErr == nil {
			return errDestinationExists
		}
		return err
	}
	// Local publication links the stage to its final name. Some SFTP servers
	// rename it instead. Either way the temporary name can be removed now.
	_ = to.remove(stage)
	if task.MobileFile && task.Direction == domain.TransferUpload && filepath.Dir(filepath.Dir(source)) == route.scratch {
		_ = os.Remove(source)
		_ = os.Remove(filepath.Dir(source))
	}
	return nil
}

func alternateTransferPath(target, id string) string {
	ext := path.Ext(strings.ReplaceAll(target, "\\", "/"))
	return strings.TrimSuffix(target, ext) + " (" + id[:min(8, len(id))] + ")" + ext
}

func sameTransferSource(a, b os.FileInfo) bool {
	return b.Mode().IsRegular() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (a *App) rememberTransferSource(id string, info os.FileInfo) error {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	for i := range a.transfers {
		t := &a.transfers[i]
		if t.ID != id {
			continue
		}
		if t.SourceSize != nil {
			if info.Size() != *t.SourceSize || !info.ModTime().Equal(t.SourceTime) {
				return errSourceChanged
			}
			return nil
		}
		size := info.Size()
		t.SourceSize, t.SourceTime, t.Total = &size, info.ModTime(), size
		if err := a.saveTransfersLocked(); err != nil {
			t.SourceSize, t.SourceTime = nil, time.Time{}
			return err
		}
		return nil
	}
	return context.Canceled
}

func transferOffset(from, to copyFileSystem, source, stage string, size int64) (bool, int64, error) {
	info, err := to.stat(stage)
	if errors.Is(err, os.ErrNotExist) {
		return true, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	offset := info.Size()
	if !info.Mode().IsRegular() || offset < 0 || offset > size {
		return false, 0, errors.New("Transfer checkpoint is invalid. Start a new transfer.")
	}
	if offset > 0 {
		for _, start := range []int64{0, max(resumeProbe, offset-resumeProbe)} {
			length := min(resumeProbe, offset-start)
			if length <= 0 {
				continue
			}
			left, err := probeTransfer(from, source, start, length)
			if err != nil {
				return false, 0, err
			}
			right, err := probeTransfer(to, stage, start, length)
			if err != nil {
				return false, 0, err
			}
			if !bytes.Equal(left, right) {
				return false, 0, errSourceChanged
			}
		}
	}
	return false, offset, nil
}

func probeTransfer(fs copyFileSystem, name string, start, length int64) ([]byte, error) {
	file, err := fs.read(name, start)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	buf := make([]byte, length)
	_, err = io.ReadFull(file, buf)
	return buf, err
}

func copyToStage(ctx context.Context, from, to copyFileSystem, source, stage string,
	create bool, offset, size int64, update func(int64)) error {
	if !create && offset == size {
		return nil
	}
	in, err := from.read(source, offset)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := to.writeStage(stage, offset, create)
	if err != nil {
		return err
	}
	done, copyErr := copyTransferBytes(ctx, out, io.LimitReader(in, size-offset), offset, update)
	if local, ok := out.(*os.File); ok && copyErr == nil {
		copyErr = local.Sync()
	}
	if err := errors.Join(copyErr, out.Close()); err != nil {
		return err
	}
	if done != size {
		return fmt.Errorf("transfer read %d of %d bytes: %w", done, size, io.ErrUnexpectedEOF)
	}
	return nil
}

func copyTransferBytes(ctx context.Context, dst io.Writer, src io.Reader, offset int64, update func(int64)) (int64, error) {
	buf := make([]byte, 64<<10)
	nextUpdate := time.Now().Add(100 * time.Millisecond)
	for {
		if err := ctx.Err(); err != nil {
			return offset, err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			written, err := dst.Write(buf[:n])
			offset += int64(written)
			if err != nil {
				return offset, err
			}
			if written != n {
				return offset, io.ErrShortWrite
			}
			if update != nil && time.Now().After(nextUpdate) {
				update(offset)
				nextUpdate = time.Now().Add(100 * time.Millisecond)
			}
		}
		if errors.Is(readErr, io.EOF) {
			if update != nil {
				update(offset)
			}
			return offset, nil
		}
		if readErr != nil {
			return offset, readErr
		}
	}
}

func (a *App) updateTransferBytes(id string, done int64) {
	a.transferMu.Lock()
	defer a.transferMu.Unlock()
	for i := range a.transfers {
		if a.transfers[i].ID == id {
			a.transfers[i].Done = done
			break
		}
	}
	a.refresh()
}
