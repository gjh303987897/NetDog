package app

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
)

func (a *App) queueRemoteDownloads(ctx context.Context, route transferRoute, fs *filemanager.FS,
	paths []string, folder string, mobile bool) error {
	if mobile && route.scratch == "" {
		return errors.New("transfer storage is unavailable")
	}
	var tasks []domain.Transfer
	visited := 0
	var emptyFolders []string
	var add func(string, string) error
	add = func(remote, local string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		visited++
		if len(tasks) >= maxTransfers || visited > 2*maxTransfers {
			return errors.New("too many transfer tasks")
		}
		info, err := fs.Lstat(remote)
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			tasks = append(tasks, domain.Transfer{Direction: domain.TransferDownload, LocalPath: local,
				RemotePath: remote, Total: info.Size(), MobileFile: mobile, DownloadRoot: folder})
			return nil
		}
		if !info.IsDir() {
			return errors.New("Only regular files and directories can be transferred.")
		}
		entries, err := fs.List(remote)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Mode&os.ModeSymlink != 0 {
				continue
			}
			if !domain.ValidFileName(entry.Name) {
				return errors.New("This remote file name cannot be used on the local platform.")
			}
			if err := add(path.Join(remote, entry.Name), filepath.Join(local, entry.Name)); err != nil {
				return err
			}
		}
		if len(entries) == 0 && !mobile {
			emptyFolders = append(emptyFolders, local)
		}
		return nil
	}
	for _, remote := range paths {
		if name := path.Base(remote); domain.ValidFileName(name) {
			if err := add(remote, filepath.Join(folder, name)); err != nil {
				return err
			}
		} else {
			return errors.New("This remote file name cannot be used on the local platform.")
		}
	}
	if !mobile && len(emptyFolders) > 0 {
		root, err := os.OpenRoot(folder)
		if err != nil {
			return err
		}
		defer root.Close()
		for _, name := range emptyFolders {
			relative, err := filepath.Rel(folder, name)
			if err != nil {
				return err
			}
			if err := root.MkdirAll(relative, 0o755); err != nil {
				return err
			}
		}
	}
	return a.queueTransferTasks(route, tasks)
}

func (a *App) saveTransferToDevice(task domain.Transfer) {
	a.transferMu.Lock()
	q := &a.transferQueue
	route := q.routes[task.Route]
	if route.scratch == "" || q.handling[task.ID] || !a.transferHasStatusLocked(task.ID, domain.TransferReady) || !domain.ValidFileName(task.ID) || !domain.ValidFileName(task.Label()) {
		a.transferMu.Unlock()
		return
	}
	if q.handling == nil {
		q.handling = make(map[string]bool)
	}
	q.handling[task.ID] = true
	a.transferMu.Unlock()
	go func() {
		source := filepath.Join(route.scratch, task.ID, task.Label())
		if task.Alternate {
			source = alternateTransferPath(source, task.ID)
		}
		saved, err := mygo.Dialog.SaveCopy(source, task.Label())
		a.changeTransfer(task.ID, func(t *domain.Transfer) bool {
			delete(a.transferQueue.handling, task.ID)
			if err != nil {
				t.Error = err.Error()
			} else if saved != "" {
				t.Status, t.Error = domain.TransferDone, ""
			}
			return true
		})
		if err == nil && saved != "" {
			_ = os.Remove(source)
			_ = os.Remove(filepath.Dir(source))
		}
	}()
}

func (a *App) discardTransfer(task domain.Transfer) {
	a.transferMu.Lock()
	q := &a.transferQueue
	route := q.routes[task.Route]
	if q.handling[task.ID] || task.ID == q.active || !a.transferHasStatusLocked(task.ID, task.Status) {
		a.transferMu.Unlock()
		return
	}
	if q.handling == nil {
		q.handling = make(map[string]bool)
	}
	q.handling[task.ID] = true
	a.transferMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := a.removeTransferPart(ctx, task, route)
		a.transferMu.Lock()
		defer a.transferMu.Unlock()
		delete(q.handling, task.ID)
		for i := range a.transfers {
			if a.transfers[i].ID == task.ID {
				if err == nil {
					a.transfers = append(a.transfers[:i], a.transfers[i+1:]...)
				} else {
					a.transfers[i].Error = err.Error()
				}
				_ = a.saveTransfersLocked()
				a.refresh()
				return
			}
		}
	}()
}

const (
	transferPartPrefix       = ".netdog-part-"
	legacyTransferPartPrefix = ".netcatty-part-"
)

func removeStagedTransfer(id string, remove func(string) error) error {
	err := remove(transferPartPrefix + id)
	if errors.Is(err, os.ErrNotExist) {
		err = remove(legacyTransferPartPrefix + id)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (a *App) removeTransferPart(ctx context.Context, task domain.Transfer, route transferRoute) error {
	if !domain.ValidFileName(task.ID) {
		return errors.New("Transfer checkpoint is invalid. Start a new transfer.")
	}
	if task.MobileFile && task.Direction == domain.TransferDownload {
		if route.scratch == "" {
			return errors.New("transfer storage is unavailable")
		}
		return os.RemoveAll(filepath.Join(route.scratch, task.ID))
	}
	var err error
	if task.Direction == domain.TransferUpload {
		if task.SourceSize != nil {
			if task.Route == "" || task.Route != route.identity {
				return errors.New("Original SSH route changed")
			}
			client, dialErr := route.dial(ctx, a.approveHostKey)
			if dialErr != nil {
				return dialErr
			}
			defer client.Close()
			stop := context.AfterFunc(ctx, func() { _ = client.Close() })
			defer stop()
			err = removeStagedTransfer(task.ID, func(part string) error {
				return client.Remove(path.Join(path.Dir(task.RemotePath), part), false)
			})
		}
		if (err == nil || errors.Is(err, os.ErrNotExist)) && task.MobileFile && route.scratch != "" &&
			filepath.Dir(filepath.Dir(task.LocalPath)) == route.scratch {
			err = os.RemoveAll(filepath.Dir(task.LocalPath))
		}
	} else if task.DownloadRoot != "" {
		root, rootErr := os.OpenRoot(task.DownloadRoot)
		if errors.Is(rootErr, os.ErrNotExist) {
			return nil
		}
		if rootErr != nil {
			return rootErr
		}
		defer root.Close()
		rel, relErr := filepath.Rel(task.DownloadRoot, filepath.Dir(task.LocalPath))
		if relErr != nil {
			return relErr
		}
		err = removeStagedTransfer(task.ID, func(part string) error {
			return root.Remove(filepath.Join(rel, part))
		})
	} else {
		err = removeStagedTransfer(task.ID, func(part string) error {
			return os.Remove(filepath.Join(filepath.Dir(task.LocalPath), part))
		})
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
