package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/markdown"

	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
	cloudstorage "netcatty/internal/transport/storage"
)

type storageWorkspace struct {
	connections []domain.StorageConnection
	loaded      bool
	loadError   error
	draft       *domain.StorageConnection
	formError   string
	deleteID    string
	pane        *fileManagerPane
	page        int
	path        string
}

func (a *App) loadStorageConnections() {
	workspace := &a.storage
	if workspace.loaded || a.store == nil {
		return
	}
	workspace.loaded = true
	workspace.connections, workspace.loadError = a.store.LoadStorageConnections()
}

func (a *App) saveStorageConnections(connections []domain.StorageConnection) bool {
	if a.storage.loadError != nil {
		return false
	}
	if a.store == nil {
		a.storage.formError = a.T("Storage connections cannot be saved until the vault is available.")
		return false
	}
	if err := a.store.SaveStorageConnections(connections); err != nil {
		a.storage.formError = a.T("Could not save storage connections: %s", err)
		return false
	}
	a.storage.connections = connections
	a.storage.formError = ""
	return true
}

func (a *App) saveStorageDraft() {
	connection, err := a.storage.draft.Normalize()
	if err != nil {
		a.storage.formError = a.T(err.Error())
		return
	}
	connections := slices.Clone(a.storage.connections)
	if connection.ID == "" {
		connection.ID = rand.Text()
		connections = append(connections, connection)
	} else if index := slices.IndexFunc(connections, func(saved domain.StorageConnection) bool { return saved.ID == connection.ID }); index >= 0 {
		connections[index] = connection
	} else {
		return
	}
	if a.saveStorageConnections(connections) {
		a.storage.draft = nil
	}
}

func (a *App) disconnectStorage() {
	if pane := a.storage.pane; pane != nil {
		_ = pane.session.Close()
		a.storage.pane = nil
	}
}

func (a *App) connectStorage(connection domain.StorageConnection) {
	a.disconnectStorage()
	a.storage.page, a.storage.path = 0, ""
	pane := &fileManagerPane{locale: a.Locale(), markdown: markdown.Options{WrapCode: true}}
	parent, title := a.Window, a.T("Upload files")
	pane.session = filemanager.New(filemanager.Options{
		Title: connection.Label, Translate: a.T, NativePreview: true, NativeList: true, ShowHidden: true,
		PreviewDisabled: true, OnChange: a.refresh,
		Connect: func(ctx context.Context) (*filemanager.FS, error) {
			provider, err := cloudstorage.New(ctx, connection)
			if err != nil {
				return nil, err
			}
			return filemanager.Cloud(ctx, provider), nil
		},
		Upload: func(ctx context.Context, fs *filemanager.FS, directory string) error {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Multiple: true})
			if err != nil {
				return err
			}
			if runtime.GOOS == "android" || runtime.GOOS == "ios" {
				// The mobile picker exports private temporary copies.
				defer func() {
					for _, path := range paths {
						_ = os.Remove(path)
					}
				}()
			}
			for _, path := range paths {
				if err := filemanager.Copy(ctx, filemanager.Local(), path, fs, fs.Join(directory, filepath.Base(path))); err != nil {
					return err
				}
			}
			return nil
		},
		Download: func(ctx context.Context, fs *filemanager.FS, paths []string) error {
			return a.downloadStorageFiles(ctx, parent, fs, paths)
		},
	})
	a.storage.pane = pane
}

func (a *App) downloadStorageFiles(ctx context.Context, parent *mygo.Window, fs *filemanager.FS, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return a.downloadStorageMobile(ctx, fs, paths)
	}
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: a.T("Choose download directory"), Directory: true})
	if err != nil || len(dirs) == 0 {
		return err
	}
	for _, path := range paths {
		name := fs.Base(path)
		if !domain.ValidFileName(name) {
			return fmt.Errorf("%s", a.T("This remote file name cannot be used on the local platform."))
		}
		if err := filemanager.Copy(ctx, fs, path, filemanager.Local(), filepath.Join(dirs[0], name)); err != nil {
			return err
		}
	}
	return nil
}
