package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"netcatty/internal/domain"
	"netcatty/internal/filemanager"
	sftptransport "netcatty/internal/transport/sftp"
)

type fileManagerPane struct {
	session         *filemanager.Session
	terminal        *terminal.Terminal
	locale          string
	previewDisabled bool
	previewPercent  float32
	preview         *filemanager.Preview
	previewBitmap   *ui.Bitmap
	markdown        markdown.Options
	previewUI       filePreviewState
}

func (a *App) canOpenFileManager(id string) bool {
	session, ok := a.session(id)
	return ok && session.Status == domain.SessionConnected && a.terminals[id] != nil &&
		(session.Local || a.sessionConns[id] != nil)
}

func (a *App) toggleFileManager(id string) {
	if a.fileManagers[id] != nil {
		a.closeFileManager(id)
		a.refresh()
		return
	}
	a.openFileManager(id)
}

func (a *App) openFileManager(id string) {
	if !a.canOpenFileManager(id) || a.fileManagers[id] != nil {
		return
	}
	session, _ := a.session(id)
	directory := a.terminals[id].Dir()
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
		locale: a.Locale(), previewDisabled: a.Settings.FilePreviewDisabled,
		previewPercent: 50, markdown: markdown.Options{WrapCode: true},
	}
	a.fileManagers[id] = pane
	pane.session = filemanager.New(filemanager.Options{
		Title: session.Title, Directory: directory, CacheDir: cache, Translate: a.T,
		NativePreview: true, PreviewDisabled: a.Settings.FilePreviewDisabled, OnChange: a.refresh,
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
					a.closeFileManager(id)
				}
			})
		},
	})
	options := a.terminalOptions(id)
	options.Conn, options.OnExit, options.OnTitle, options.OnNotify = pane.session, nil, nil, nil
	options.Env, options.Scrollback = nil, -1
	pane.terminal, err = terminal.New(options)
	if err != nil {
		a.closeFileManager(id)
		return
	}
	a.Active, a.Section = id, SectionHosts
	go filemanager.CleanOpenCache(cache, time.Now())
	a.refresh()
}

func (a *App) closeFileManager(id string) {
	if pane := a.fileManagers[id]; pane != nil {
		delete(a.fileManagers, id)
		_ = pane.session.Close()
		if pane.terminal != nil {
			go pane.terminal.Close()
		}
	}
}

// SetFilePreviewEnabled applies to every open file manager and future sessions.
func (a *App) SetFilePreviewEnabled(enabled bool) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.Settings.FilePreviewDisabled = !enabled
	for _, pane := range a.fileManagers {
		pane.setPreviewEnabled(enabled)
	}
	err := a.persist()
	a.refresh()
	return err
}

func (pane *fileManagerPane) setPreviewEnabled(enabled bool) {
	pane.previewDisabled = !enabled
	pane.session.SetPreviewEnabled(enabled)
	if !enabled {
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
	label := a.T("Hide preview")
	if pane.previewDisabled {
		label = a.T("Show preview")
	}
	if ui.Button(c, label).Tooltip(label).Shrink(0).KeepFocus().Clicked() {
		pane.setPreviewEnabled(pane.previewDisabled)
		a.pendingTerminalFocus = id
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
		item = m.Item(a.T("Return to shell"))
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

func (a *App) fileManagerView(c *ui.Context, id string, autoFocus bool) bool {
	pane := a.fileManagers[id]
	if pane == nil || pane.terminal == nil {
		return false
	}
	if locale := a.Locale(); pane.locale != locale {
		pane.locale = locale
		pane.session.Refresh()
	}
	list := func() {
		view := terminal.View(c.Key("file-manager-"+id), pane.terminal).Label(a.T("File manager")).Fill()
		a.terminalFocus(view, id, autoFocus)
	}
	var surface ui.Element
	if pane.previewDisabled {
		surface = ui.Box(c.Key("file-manager-list-" + id)).Fill().MinWidth(0).MinHeight(0).Children(list)
	} else {
		surface = ui.SplitPercent(c.Key("file-manager-split-"+id), &pane.previewPercent, list, func() {
			a.fileManagerPreviewView(c, pane)
		}).Fill().MinWidth(0).MinHeight(0).SplitReset(50)
	}
	if surface.FocusWithin() && a.Active != id {
		a.Active = id
		a.reconcileMonitor()
	}
	surface.ContextMenu(func(m *ui.Menu) {
		a.fileManagerMenu(m, id)
	})
	return true
}
