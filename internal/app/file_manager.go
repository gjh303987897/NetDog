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
	"netcatty/internal/mobileterm"
	"netcatty/internal/theme"
	sftptransport "netcatty/internal/transport/sftp"
)

type fileManagerPane struct {
	session       *filemanager.Session
	terminal      desktopTerminal
	mobileTerm    *mobileterm.Session
	terminalError error
	graphical     fileManagerGraphicalState
	locale        string
	previewOpen   bool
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
	if !a.canOpenFileManager(id) || a.fileManagers[id] != nil ||
		(a.mobile == nil && !a.canAddToolPane(id, toolFiles)) {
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
		locale: a.Locale(), markdown: markdown.Options{WrapCode: true},
	}
	graphical := a.Settings.ResolvedFileManagerMode(mobile) == domain.FileManagerGraphical
	a.fileManagers[id] = pane
	pane.session = filemanager.New(filemanager.Options{
		Title: session.Title, Directory: directory, CacheDir: cache, Translate: a.T,
		NativePreview: true, Graphical: graphical, PreviewDisabled: true, OnChange: a.refresh,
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
	if !graphical {
		a.prepareFileManagerTerminal(id, pane)
	}
	a.Section = SectionHosts
	if !mobile {
		a.addToolPane(id, toolFiles)
	}
	go filemanager.CleanOpenCache(cache, time.Now())
	a.refresh()
}

func (a *App) prepareFileManagerTerminal(id string, pane *fileManagerPane) {
	pane.terminalError = nil
	if a.mobile != nil {
		if pane.mobileTerm == nil {
			pane.mobileTerm = mobileterm.New(pane.session, 1, a.refresh, nil)
		}
	} else if pane.terminal == nil {
		pane.terminal, pane.terminalError = a.newFileManagerTerminal(id, pane.session)
	}
}

func (a *App) setFileManagerMode(mode domain.FileManagerMode) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.Settings.FileManagerMode = domain.NormalizeFileManagerMode(mode)
	terminal := a.Settings.ResolvedFileManagerMode(a.mobile != nil) == domain.FileManagerTerminal
	for id, pane := range a.fileManagers {
		pane.session.SetTerminalVisible(terminal)
		if terminal {
			a.prepareFileManagerTerminal(id, pane)
		}
		if paneID := a.toolPaneID(id, toolFiles); paneID != "" && a.activePane() == paneID {
			a.requestPaneFocus(paneID)
		}
	}
	err := a.persist()
	a.refresh()
	return err
}

func (a *App) fileManagerModeSetting(c *ui.Context) {
	mode := string(a.Settings.ResolvedFileManagerMode(a.mobile != nil))
	ui.Row(c.Key("file-manager-mode")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.T("File manager mode")).Grow(1).MinWidth(0)
		if a.selectValue(c, &mode,
			[]string{string(domain.FileManagerGraphical), string(domain.FileManagerTerminal)},
			[]string{"Graphical mode", "Terminal mode"}, "File manager mode").MinWidth(0).Height(44).Changed() {
			_ = a.setFileManagerMode(domain.FileManagerMode(mode))
		}
	})
}

func (a *App) closeFileManager(id string) {
	if pane := a.fileManagers[id]; pane != nil {
		delete(a.fileManagers, id)
		pane.closePreviewPDF()
		_ = pane.session.Close()
		if pane.mobileTerm != nil {
			pane.mobileTerm.Close()
		}
		if pane.terminal != nil {
			go pane.terminal.Close()
		}
	}
}

func (a *App) dismissFileManager(id string) {
	if paneID := a.toolPaneID(id, toolFiles); paneID != "" {
		a.closeToolPane(paneID)
		return
	}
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
			if paneID := a.toolPaneID(id, toolFiles); pane.previewOpen && paneID != "" && a.activePane() == paneID {
				a.requestPaneFocus(paneID)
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
		if paneID := a.toolPaneID(id, toolFiles); paneID != "" {
			a.requestPaneFocus(paneID)
		}
		a.refresh()
	}
}

func (a *App) tabPaneTarget(id string) string {
	if a.workspaceRoot(a.Active) == id {
		return a.activePane()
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
	paneID := a.toolPaneID(id, toolFiles)
	pane := a.fileManagers[id]
	if pane == nil {
		return
	}
	if locale := a.Locale(); pane.locale != locale {
		pane.locale = locale
		pane.session.Refresh()
	}
	surface := ui.Column(c).Fill().MinWidth(0).MinHeight(0).Background(colors.PanelRaised)
	surface.Children(func() {
		ui.Row(c).FillWidth().Padding(7, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Files")).Bold().SingleLine().Grow(1).MinWidth(0)
			if session, ok := a.session(id); ok && session.Local {
				if entry, found := pane.session.CurrentEntry(); found {
					if engine := databaseFileEngine(entry.Name); !entry.Mode.IsDir() && engine != "" &&
						ui.Button(c, a.T("Open in Databases")).Shrink(0).KeepFocus().Clicked() {
						a.openLocalDatabaseFile(entry.Path, engine)
					}
				}
			}
			a.fileManagerPreviewButton(c, id)
			if ui.ButtonBase(c).Label(a.T("Close file manager")).Tooltip(a.T("Close file manager")).
				KeepFocus().Size(26, 26).Shrink(0).Radius(5).Children(func() {
				ui.Icon(c, iconClose).FontSize(12)
			}).Clicked() {
				a.dismissFileManager(id)
				c.Invalidate()
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		if pane.previewOpen {
			content := ui.Box(c.Key("file-manager-preview-body-" + id)).Grow(1).FillWidth().MinWidth(0).MinHeight(0).
				Focusable().FocusRing(false).Label(a.T("File preview surface"))
			a.toolPaneFocus(content, paneID)
			content.Children(func() { a.fileManagerPreviewView(c, pane) })
			if content.Shortcut(0, ui.KeyEscape) {
				pane.setPreviewOpen(false)
				a.requestPaneFocus(paneID)
			}
		} else if a.Settings.ResolvedFileManagerMode(false) == domain.FileManagerGraphical {
			a.graphicalFilesView(c, id, pane, false)
		} else if pane.terminal != nil {
			view := desktopTerminalView(c.Key("file-manager-"+id), pane.terminal).Label(a.T("File manager")).Fill()
			a.toolPaneFocus(view, paneID)
		} else if pane.terminalError != nil {
			ui.Text(c, a.T("Could not start file manager terminal: %s", pane.terminalError)).Padding(10)
		}
	})
	a.trackToolFocus(surface, paneID)
	surface.ContextMenu(func(m *ui.Menu) {
		a.fileManagerMenu(m, id)
		a.splitMenu(m, paneID)
	})
}
