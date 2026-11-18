//go:build android || ios

package app

import (
	"context"
	"path/filepath"

	"github.com/egoist/mygo"

	"netcatty/internal/filemanager"
)

func (a *App) downloadStorageMobile(ctx context.Context, fs *filemanager.FS, paths []string) error {
	cache, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		return err
	}
	return a.saveMobileFiles(ctx, fs, paths, filepath.Join(cache, "storage"))
}
