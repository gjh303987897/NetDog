package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
	"netdog/internal/i18n"
	"netdog/internal/mobileterm"
	"netdog/internal/theme"
)

const fileManagerToolbarPadding = 8

type fileManagerPane struct {
	filePreviewPanel

	session       *filemanager.Session
	terminal      desktopTerminal
	mobileTerm    *mobileterm.Session
	terminalError error
	transferRoute string
	transfersOpen bool
	graphical     fileManagerGraphicalState
	locale        string
	previewOpen   bool
}

func (a *App) canOpenFileManager(id string) bool {
	session, ok := a.session(id)
	if !ok || !session.IsTerminal() || session.Status != domain.SessionConnected {
		return false
	}
	if a.mobile != nil {
		return a.sessionConns[id] != nil
	}
	return a.terminals[id] != nil && (session.Local || a.sessionConns[id] != nil)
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
	mobile := a.mobile != nil
	// Capture the connected route, including its final target and credentials,
	// instead of looking up a potentially edited vault host.
	var route []domain.Host
	if !session.Local {
		route = a.sessionConns[id].Route()
	}
	transfer := a.transferRoute(route)
	a.activateTransfers(transfer)
	cache, err := os.UserCacheDir()
	if mygo.App.IsReady() {
		cache, err = mygo.App.Path(mygo.PathCache)
	} else {
		cache = filepath.Join(cache, "netdog")
	}
	if err != nil {
		cache, err = os.MkdirTemp("", "netdog-file-manager-")
		if err != nil {
			return
		}
	}
	cache = filepath.Join(cache, "file-manager")
	parent := a.Window
	pane := &fileManagerPane{
		transferRoute: transfer.identity, locale: a.Locale(),
	}
	graphical := a.Settings.ResolvedFileManagerMode(mobile) == domain.FileManagerGraphical
	a.fileManagers[id] = pane
	options := filemanager.Options{
		Title: session.Title, Directory: a.fileManagerDirectory(session), CacheDir: cache, Translate: a.T,
		NativePreview: true, Graphical: graphical, PreviewDisabled: true, OnChange: a.refresh,
		Connect: func(context.Context) (*filemanager.FS, error) {
			return filemanager.Local(), nil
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
			return a.queueUploads(ctx, transfer, paths, directory, mobile)
		},
		Download: func(ctx context.Context, fs *filemanager.FS, paths []string) error {
			if len(paths) == 0 {
				return nil
			}
			folder := ""
			if !mobile {
				folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent: parent, Title: a.T("Choose download directory"), Directory: true,
				})
				if err != nil || len(folders) == 0 {
					return err
				}
				folder = folders[0]
			}
			return a.queueRemoteDownloads(ctx, transfer, fs, paths, folder, mobile)
		},
		OnNotice: func(source string, args ...any) {
			kind := notificationInfo
			switch source {
			case "File operation failed: %s":
				kind = notificationError
			case "The terminal directory is unavailable; showing the home directory.", "Enter a valid file name without path separators.", "Upload and download are available in SSH sessions.":
				kind = notificationWarning
			case "Opened with the default application.":
				kind = notificationSuccess
			}
			a.update(func() {
				if a.fileManagers[id] == pane {
					a.setNotice(kind, i18n.M(source, args...))
				}
			})
		},
		OnExit: func() {
			a.update(func() {
				if a.fileManagers[id] == pane {
					a.dismissFileManager(id)
				}
			})
		},
	}
	if !session.Local {
		options.Connect = a.sftpFileConnector(transfer)
		options.ConnectPreview = options.Connect
	}
	pane.session = filemanager.New(options)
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

func (a *App) fileManagerDirectory(session domain.Session) string {
	if !session.Local {
		if highlight := a.terminalHighlights[session.ID]; highlight != nil {
			return highlight.output.Dir()
		}
		return ""
	}
	dir := a.terminals[session.ID].Dir()
	// MyGo decodes file URLs, leaving the leading slash of /C:/... on Windows.
	if runtime.GOOS == "windows" && strings.HasPrefix(dir, "/") && filepath.VolumeName(dir[1:]) != "" {
		dir = dir[1:]
	}
	if filepath.IsAbs(dir) && !strings.ContainsRune(dir, 0) {
		return dir
	}
	return localShellDirectory(session.ID)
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
	if open {
		pane.transfersOpen = false
	} else {
		pane.resetPreview()
	}
}

func (a *App) setFileManagerPreview(id string, pane *fileManagerPane, open bool) {
	pane.setPreviewOpen(open)
	if paneID := a.toolPaneID(id, toolFiles); paneID != "" {
		a.requestPaneFocus(paneID)
	}
	a.refresh()
}

func (a *App) fileManagerPreviewButton(c *ui.Context, id string, pane *fileManagerPane, height float32) {
	label := a.T("Show preview")
	if pane.previewOpen {
		label = a.T("Hide preview")
	}
	tooltip := label
	if a.Settings.FilePreviewDisabled {
		tooltip = a.T("Enable file previews in Settings.")
	}
	if ui.Button(c, label).Tooltip(tooltip).Disabled(a.Settings.FilePreviewDisabled).
		PaddingX(fileManagerToolbarPadding).Height(height).Shrink(0).KeepFocus().Clicked() {
		a.setFileManagerPreview(id, pane, !pane.previewOpen)
	}
}

func (a *App) fileManagerToolbar(c *ui.Context, id string, pane *fileManagerPane, height float32, mobile bool) {
	if !pane.previewOpen && !pane.transfersOpen && a.Settings.ResolvedFileManagerMode(mobile) == domain.FileManagerGraphical {
		a.fileManagerActionsButton(c, id, pane, height)
	}
	a.fileManagerTransfersButton(c, pane, height)
	a.fileManagerPreviewButton(c, id, pane, height)
}

func (a *App) tabPaneTarget(id string) string {
	if a.workspaceRoot(a.Active) == id {
		return a.activePane()
	}
	return id
}

func (a *App) fileManagerMenu(m *ui.Menu, id string) {
	open := a.fileManagers[id] != nil
	if !open && !a.canOpenFileManager(id) {
		return
	}
	label := "Open file manager"
	if open {
		label = "Close file manager"
	}
	item := m.Item(a.T(label)).ID(label)
	if mods, key := shortcutKey(a.shortcuts()[domain.ShortcutFileManager]); key != ui.KeyUnknown {
		item.Shortcut(mods, key)
	}
	if item.Chosen() {
		if !open {
			a.SelectSession(id)
		}
		a.toggleFileManager(id)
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
			ui.Row(c.Key("file-manager-toolbar")).Wrap().Gap(6).MinWidth(0).Shrink(1).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				if session, ok := a.session(id); ok && session.Local {
					if entry, found := pane.session.CurrentEntry(); found {
						if !entry.Mode.IsDir() && isSQLiteDatabaseFile(entry.Name) &&
							ui.Button(c, a.T("Open in Databases")).Shrink(0).KeepFocus().Clicked() {
							a.openLocalSQLiteFile(entry.Path)
							c.Invalidate()
						}
					}
				}
				a.fileManagerToolbar(c, id, pane, 36, false)
			})
			if ui.ButtonBase(c).Label(a.T("Close file manager")).Tooltip(a.T("Close file manager")).
				KeepFocus().Size(26, 26).Shrink(0).Radius(5).Children(func() {
				ui.Icon(c, iconClose).FontSize(12)
			}).Clicked() {
				a.dismissFileManager(id)
				c.Invalidate()
			}
		})
		ui.Divider(c).Background(c.Theme().Border)
		graphical := a.Settings.ResolvedFileManagerMode(false) == domain.FileManagerGraphical
		fileManagerBody(c, pane, graphical, func() {
			if pane.previewOpen {
				content := ui.Box(c.Key("file-manager-preview-body-" + id)).Grow(1).FillWidth().MinWidth(0).MinHeight(0).
					Focusable().FocusRing(false).Label(a.T("File preview surface"))
				a.toolPaneFocus(content, paneID)
				hide := func() { a.setFileManagerPreview(id, pane, false) }
				content.Children(func() { a.fileManagerPreviewView(c, pane, hide) })
				if content.Shortcut(0, ui.KeyEscape) {
					hide()
				}
			} else if pane.transfersOpen {
				a.transferList(c, pane.transferRoute, 0, paneID)
			} else if graphical {
				a.graphicalFilesView(c, id, pane, false)
			} else if pane.terminal != nil {
				view := desktopTerminalView(c.Key("file-manager-"+id), pane.terminal).Label(a.T("File manager")).Fill()
				a.toolPaneFocus(view, paneID)
			} else if pane.terminalError != nil {
				ui.Text(c, a.T("Could not start file manager terminal: %s", pane.terminalError)).Padding(10)
			}
		})
	})
	a.trackToolFocus(surface, paneID)
	surface.ContextMenu(func(m *ui.Menu) {
		a.fileManagerMenu(m, id)
		a.splitMenu(m, paneID)
	})
}
