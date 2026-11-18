//go:build !android && !ios

package app

import (
	"context"
	"errors"

	"netcatty/internal/filemanager"
)

func (a *App) downloadStorageMobile(context.Context, *filemanager.FS, []string) error {
	return errors.ErrUnsupported
}
