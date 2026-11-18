package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"netcatty/internal/applepreview"
	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
	"netcatty/internal/theme"
	sftptransport "netcatty/internal/transport/sftp"
)

type fileManagerPane struct {
	session       *filemanager.Session
	terminal      desktopTerminal
	locale        string
	previewOpen   bool
	panelPercent  float32
	preview       *filemanager.Preview
	previewBitmap *ui.Bitmap
	previewPDF    applepreview.DocumentView
	markdown      markdown.Options
	previewUI     filePreviewState
}

func (a *App) canOpenFileManager(id string) bool {
	session, ok := a.session(id)
	if a.mobile != nil {
		return ok && session.Status == domain.SessionConnected && a.sessionConns[id] != nil
	}
	return ok && session.Status == domain.SessionConnected && a.terminals[id] != nil &&
		(session.Local || a.sessionConns[id] != nil)
}

func (a *App) toggleFileManager(id string) {
	if a.fileManagers[id] != nil {
		a.dismissFileManager(id)
		return
	}
	a.openFileManager(id)
}

func (a *App) openFileManager(id string) {
	if !a.canOpenFileManager(id) || a.fileManagers[id] != nil {
		return
	}
	session, _ := a.session(id)
	directory := ""
	mobile := a.mobile != nil
	if !mobile {
		directory = a.terminals[id].Dir()
	}
	known, verify := a.knownHostsPath, a.Settings.VerifyHostKeys
	// Capture the connected route, including its final target and credentials,
	// instead of looking up a potentially edited vault host.
	var route []domain.Host
	if !session.Local {
		route = a.sessionConns[id].Route()
	}
	cache, err := os.UserCacheDir()
	if mygo.App.IsReady() {
		cache, err = mygo.App.Path(mygo.PathCache)
	} else {
		cache = filepath.Join(cache, "netcatty")
	}
	if err != nil {
		cache, err = os.MkdirTemp("", "netcatty-file-manager-")
		if err != nil {
			return
		}
	}
	cache = filepath.Join(cache, "file-manager")
	parent := a.Window
	pane := &fileManagerPane{
		locale: a.Locale(), panelPercent: 50, markdown: markdown.Options{WrapCode: true},
	}
	a.fileManagers[id] = pane
	pane.session = filemanager.New(filemanager.Options{
		Title: session.Title, Directory: directory, CacheDir: cache, Translate: a.T,
		NativePreview: true, NativeList: mobile, PreviewDisabled: true, OnChange: a.refresh,
		Connect: func(ctx context.Context) (*filemanager.FS, error) {
			if session.Local {
				return filemanager.Local(), nil
			}
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			client, err := sftptransport.DialRouteWithApproval(ctx, route, known, verify, a.approveHostKey)
			if err != nil {
				return nil, err
			}
			return filemanager.Remote(client), nil
		},
		Open: mygo.Shell.OpenPath,
		Upload: func(ctx context.Context, fs *filemanager.FS, directory string) error {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: parent, Title: a.T("Upload files"), Multiple: true,
			})
			if err != nil {
				return err
			}
			if mobile {
				defer func() {
					for _, picked := range paths {
						_ = os.Remove(picked)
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
			if len(paths) == 0 {
				return nil
			}
			if mobile {
				return a.saveMobileFiles(ctx, fs, paths, cache)
			}
			folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: parent, Title: a.T("Choose download directory"), Directory: true,
			})
			if err != nil || len(folders) == 0 {
				return err
			}
			for _, path := range paths {
				name := fs.Base(path)
				// A remote path component must stay one local path component.
				if !domain.ValidFileName(name) {
					return fmt.Errorf("%s", a.T("This remote file name cannot be used on the local platform."))
				}
				if err := filemanager.Copy(ctx, fs, path, filemanager.Local(), filepath.Join(folders[0], name)); err != nil {
					return err
				}
			}
			return nil
		},
		OnExit: func() {
			a.update(func() {
				if a.fileManagers[id] == pane {
					a.dismissFileManager(id)
				}
			})
		},
	})
	if !mobile {
		pane.terminal, err = a.newFileManagerTerminal(id, pane.session)
		if err != nil {
			a.closeFileManager(id)
			return
		}
	}
	a.Active, a.Section = id, SectionHosts
	a.pendingTerminalFocus, a.pendingFileFocus = "", id
	go filemanager.CleanOpenCache(cache, time.Now())
	a.refresh()
}

func (a *App) closeFileManager(id string) {
	if pane := a.fileManagers[id]; pane != nil {
		delete(a.fileManagers, id)
		pane.closePreviewPDF()
		_ = pane.session.Close()
		if pane.terminal != nil {
			go pane.terminal.Close()
		}
	}
	if a.focusedFileManager == id {
		a.focusedFileManager = ""
	}
	if a.pendingFileFocus == id {
		a.pendingFileFocus = ""
	}
}

func (a *App) dismissFileManager(id string) {
	a.closeFileManager(id)
	if a.Active == id {
		a.pendingTerminalFocus = id
	}
	a.refresh()
}

// SetFilePreviewEnabled controls availability. Enabling keeps the file list
// visible until the user explicitly opens a preview.
func (a *App) SetFilePreviewEnabled(enabled bool) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.Settings.FilePreviewDisabled = !enabled
	if !enabled {
		for id, pane := range a.fileManagers {
			if pane.previewOpen && a.focusedFileManager == id {
				a.pendingFileFocus = id
			}
			pane.setPreviewOpen(false)
		}
	}
	err := a.persist()
	a.refresh()
	return err
}

func (pane *fileManagerPane) setPreviewOpen(open bool) {
	pane.previewOpen = open
	pane.session.SetPreviewEnabled(open)
	if !open {
		pane.closePreviewPDF()
		pane.preview, pane.previewBitmap = nil, nil
		pane.markdown = markdown.Options{WrapCode: true}
		pane.previewUI = filePreviewState{}
	}
}

func (a *App) fileManagerPreviewButton(c *ui.Context, id string) {
	pane := a.fileManagers[id]
	if pane == nil {
		return
	}
	label := a.T("Show preview")
	if pane.previewOpen {
		label = a.T("Hide preview")
	}
	tooltip := label
	if a.Settings.FilePreviewDisabled {
		tooltip = a.T("Enable file previews in Settings.")
	}
	if ui.Button(c, label).Tooltip(tooltip).Disabled(a.Settings.FilePreviewDisabled).Shrink(0).KeepFocus().Clicked() {
		pane.setPreviewOpen(!pane.previewOpen)
		a.pendingTerminalFocus, a.pendingFileFocus = "", id
		a.refresh()
	}
}

func (a *App) fileManagerTabTarget(id string) string {
	if active, ok := a.session(a.Active); ok && active.RootID == id {
		return active.ID
	}
	return id
}

func (a *App) fileManagerMenu(m *ui.Menu, id string) {
	var item *ui.MenuItem
	if a.fileManagers[id] != nil {
		item = m.Item(a.T("Close file manager"))
	} else if a.canOpenFileManager(id) {
		item = m.Item(a.T("Open file manager"))
	}
	if item != nil {
		mods, key := shortcutKey(a.shortcuts()[domain.ShortcutFileManager])
		if key != ui.KeyUnknown {
			item.Shortcut(mods, key)
		}
		if item.Chosen() {
			a.toggleFileManager(id)
		}
	}
}

func (a *App) fileManagerView(c *ui.Context, id string, colors theme.Palette) {
	pane := a.fileManagers[id]
	if pane == nil || pane.terminal == nil {
		return
	}
	if locale := a.Locale(); pane.locale != locale {
		pane.locale = locale
		pane.session.Refresh()
	}
	surface := ui.Column(c.Key("file-manager-panel-" + id)).Fill().MinWidth(0).MinHeight(0).Clip().
		Label(a.T("File manager pane")).Role(ui.RoleGroup).Background(colors.PanelRaised)
	a.panelIntro(c, surface)
	surface.Children(func() {
		ui.Row(c).FillWidth().Padding(7, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Files")).Bold().SingleLine().Grow(1).MinWidth(0)
			a.fileManagerPreviewButton(c, id)
			if ui.ButtonBase(c).Label(a.T("Close file manager")).Tooltip(a.T("Close file manager")).
				KeepFocus().Size(26, 26).Shrink(0).Radius(5).Children(func() {
				ui.Icon(c, iconClose).FontSize(12)
			}).Clicked() {
				a.dismissFileManager(id)
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		if pane.previewOpen {
			content := ui.Box(c.Key("file-manager-preview-body-" + id)).Grow(1).FillWidth().MinWidth(0).MinHeight(0).
				Focusable().FocusRing(false).Label(a.T("File preview surface"))
			a.fileManagerFocus(content, id)
			content.Children(func() { a.fileManagerPreviewView(c, pane) })
			if content.Shortcut(0, ui.KeyEscape) {
				pane.setPreviewOpen(false)
				a.pendingFileFocus = id
			}
		} else {
			view := desktopTerminalView(c.Key("file-manager-"+id), pane.terminal).Label(a.T("File manager")).Fill()
			a.fileManagerFocus(view, id)
		}
	})
	if surface.FocusWithin() && a.pendingTerminalFocus == "" && a.pendingFileFocus == "" {
		a.Active, a.focusedTerminal, a.focusedFileManager = id, id, id
		a.reconcileMonitor()
	}
	surface.ContextMenu(func(m *ui.Menu) {
		a.fileManagerMenu(m, id)
	})
}

func (a *App) fileManagerFocus(view ui.Element, id string) {
	if a.pendingFileFocus == id && a.pendingTerminalFocus == "" {
		view.Focus()
		a.pendingFileFocus = ""
		a.Active, a.focusedTerminal, a.focusedFileManager = id, id, id
	}
}
