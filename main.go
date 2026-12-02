//go:build !android && !ios

package main

import (
	_ "embed"
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"netdog/internal/app"
	"netdog/internal/brand"
	"netdog/internal/cli"
	"netdog/internal/mcp"
	"netdog/internal/store"
	"netdog/public"
)

//go:embed public/tray-icon.png
var trayIcon []byte

func main() {
	mygo.App.SetName(brand.Name)
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		os.Exit(cli.Run(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(mcp.Run())
	}
	importPath := flag.String("import", "", "import hosts from a compatible vault export")
	flag.Parse()
	if err := mygo.App.RegisterURLScheme(brand.Slug); err != nil {
		log.Printf("deep links: %v", err)
	}

	state := app.New()
	state.Section = app.SectionServices
	mygo.App.WhenReady(func() {
		// Read appearance before creating the native window. AttachStore stays
		// below window creation because it also starts restored sessions.
		var nativeStore *store.Store
		userData, err := desktopProfile()
		if err != nil {
			log.Printf("native state directory: %v", err)
			state.ReportProfileError()
		} else {
			nativeStore, err = store.OpenSystemVault(filepath.Join(userData, "native"), mygo.Secrets.Service(brand.Identifier), mygo.ErrSecretNotFound)
			if err != nil {
				log.Printf("native state: %v", err)
			} else if saved, found, loadErr := nativeStore.LoadForApp(); loadErr != nil {
				err = loadErr
				nativeStore = nil
				log.Printf("native window settings: %v", err)
			} else if found {
				state.Settings = saved.Settings
			}
		}
		state.ApplyLanguage()
		state.ApplyAppearance()
		win := mygo.NewWindow(state.WindowOptions(runtime.GOOS))
		state.Window = win
		win.OnFocus(win.Invalidate)
		win.OnBlur(win.Invalidate)
		win.OnShow(win.Invalidate)
		win.OnHide(win.Invalidate)
		win.OnShow(func() { state.SetMonitoringWindowHidden(false) })
		win.OnHide(func() { state.SetMonitoringWindowHidden(true) })
		state.ObservePrivateKeyView()
		if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
			if err := win.SetIcon(public.AppIconPNG); err != nil {
				log.Printf("window icon: %v", err)
			}
		}
		if userData != "" && nativeStore == nil {
			message := "Could not unlock the vault with the system credential store. Your saved data was left untouched."
			if runtime.GOOS == "linux" && errors.Is(err, errors.ErrUnsupported) {
				message = "The vault needs an unlocked Secret Service on Linux, such as GNOME Keyring or KWallet. Your saved data was left untouched."
			}
			result, dialogErr := mygo.Dialog.Message(mygo.MessageOptions{
				Parent: win, Type: mygo.MessageWarning, Title: state.T("Vault unavailable"),
				Message: state.T(message), Buttons: []string{state.T("Use for this run only"), state.T("Quit")},
				DefaultButton: 1, CancelButton: 1,
			})
			if dialogErr != nil || result.Button != 0 {
				mygo.App.Quit()
				return
			}
			state.ReportSessionOnlyVault()
			scratch, err := os.MkdirTemp("", "netdog-session-*")
			if err != nil {
				log.Printf("temporary session state: %v", err)
			} else {
				state.SetKnownHostsPath(filepath.Join(scratch, "known_hosts"))
				win.OnClosed(func() { _ = os.RemoveAll(scratch) })
			}
		}
		if nativeStore != nil {
			state.SetKnownHostsPath(filepath.Join(userData, "known_hosts"))
			if err := state.StartBridge(userData); err != nil {
				log.Printf("control bridge: %v", err)
			}
			if err := state.AttachStore(nativeStore); err != nil {
				log.Printf("native state: %v", err)
				state.ReportProfileError()
			}
		}
		if *importPath != "" {
			count, err := state.Import(*importPath)
			if err != nil {
				log.Printf("import: %v", err)
			} else {
				log.Printf("imported %d hosts", count)
			}
		}
		win.OnClosed(state.CloseAll)
		mygo.App.OnOpenURL(state.HandleDeepLink)
		mygo.Theme.OnUpdated(func() {
			win.Invalidate()
		})
		installMenu(state)
		tray := installTray(state, win)
		mygo.App.OnLocaleChanged(func(string) {
			installMenu(state)
			if tray != nil {
				tray.SetMenu(trayMenu(state, win))
			}
			win.Invalidate()
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func desktopProfile() (string, error) {
	appData, err := mygo.App.Path(mygo.PathAppData)
	if err != nil {
		return "", err
	}
	if err := store.MigrateDesktopProfile(appData); err != nil {
		return "", err
	}
	return mygo.App.Path(mygo.PathUserData)
}

func trayMenu(app *app.App, win *mygo.Window) *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: app.T("Show NetDog"), Click: func(*mygo.MenuItem, *mygo.Window) {
			win.Show()
			win.Focus()
		}},
		{Label: app.T("New Local Terminal"), Click: func(*mygo.MenuItem, *mygo.Window) {
			app.OpenLocalTerminal()
			win.Show()
			win.Focus()
		}},
		mygo.Separator(),
		{Label: app.T("Quit"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

func installTray(app *app.App, win *mygo.Window) *mygo.Tray {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "main",
		Icon:    trayIcon,
		ToolTip: brand.Name,
		Menu:    trayMenu(app, win),
	})
	if err != nil {
		log.Printf("tray: %v", err)
		return nil
	}
	tray.OnClick(func() {
		win.Show()
		win.Focus()
	})
	return tray
}

func installMenu(app *app.App) {
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: app.T("File"), Submenu: []*mygo.MenuItem{
			{Label: app.T("New Local Terminal"), Click: func(*mygo.MenuItem, *mygo.Window) {
				app.OpenLocalTerminal()
			}},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	}))
}
