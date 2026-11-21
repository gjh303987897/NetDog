//go:build android || ios

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
)

func (a *App) downloadStorageMobile(ctx context.Context, fs *filemanager.FS, paths []string) error {
	cache, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		return err
	}
	cache = filepath.Join(cache, "storage")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(cache, "download-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, remote := range paths {
		name := fs.Base(remote)
		if !domain.ValidFileName(name) {
			return fmt.Errorf("%s", a.T("This remote file name cannot be used on the local platform."))
		}
		local := filepath.Join(dir, name)
		if err := filemanager.Copy(ctx, fs, remote, filemanager.Local(), local); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := mygo.Dialog.SaveCopy(local, name); err != nil {
			return err
		}
	}
	return nil
}
