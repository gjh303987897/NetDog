package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
)

func (a *App) mobileFilesView(c *ui.Context, id string) bool {
	pane := a.fileManagers[id]
	if pane == nil {
		return false
	}
	state := pane.session.Snapshot()
	ui.Column(c.Key("mobile-files-" + id)).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
		ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			label := "Back to terminal"
			if pane.previewOpen {
				label = "Back to files"
			}
			if ui.Button(c, a.T(label)).Height(44).Clicked() {
				if pane.previewOpen {
					pane.setPreviewOpen(false)
				} else {
					a.dismissFileManager(id)
				}
			}
			if !pane.previewOpen {
				ui.Spacer(c)
				if ui.Button(c, a.T("Upload")).Height(44).Disabled(state.Busy || state.Path == "").Clicked() {
					pane.session.Act(filemanager.UploadFiles, "")
				}
			}
		})
		if pane.previewOpen {
			ui.Box(c).Grow(1).FillWidth().MinHeight(0).Children(func() { a.fileManagerPreviewView(c, pane) })
			return
		}
		ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, a.T("Up")).Disabled(state.Busy || state.Path == "").Height(44).Clicked() {
				pane.session.Act(filemanager.ParentDirectory, "")
			}
			ui.Text(c, state.Path).SingleLine().Grow(1).MinWidth(0).Font("monospace").FontSize(12)
			if ui.Button(c, "↻").Label(a.T("Refresh")).Disabled(state.Busy || state.Path == "").Height(44).Clicked() {
				pane.session.Act(filemanager.ReloadDirectory, "")
			}
		})
		if state.Notice != "" {
			ui.Text(c, state.Notice).FontSize(12).Padding(4, 12)
		}
		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).Padding(6, 12).Gap(6).FillWidth().Children(func() {
				for _, entry := range state.Entries {
					ui.Row(c.Key(entry.Path)).Gap(8).FillWidth().Children(func() {
						label := entry.Name
						if entry.Mode.IsDir() {
							label += "/"
						}
						if ui.Button(c, label).Label(label).MinWidth(0).Grow(1).Height(44).
							Disabled(state.Busy || (!entry.Mode.IsDir() && a.Settings.FilePreviewDisabled)).Clicked() {
							if entry.Mode.IsDir() {
								pane.session.Act(filemanager.OpenEntry, entry.Path)
							} else {
								pane.session.Act(filemanager.SelectEntry, entry.Path)
								pane.setPreviewOpen(true)
							}
						}
						if !entry.Mode.IsDir() && ui.Button(c, "↓").Label(a.T("Download")).Disabled(state.Busy).Height(44).Clicked() {
							pane.session.Act(filemanager.DownloadEntry, entry.Path)
						}
					})
				}
				if len(state.Entries) == 0 && !state.Busy && state.Path != "" {
					ui.Text(c, a.T("This directory is empty")).TextColor(c.Theme().TextMuted)
				}
			})
		})
	})
	return true
}

func (a *App) saveMobileFiles(ctx context.Context, fs *filemanager.FS, paths []string, cache string) error {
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
