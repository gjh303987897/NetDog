package main

import (
	_ "embed"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/app"
	"netcatty/internal/cli"
	"netcatty/internal/mcp"
	"netcatty/internal/plugins"
	"netcatty/internal/store"
)

//go:embed public/tray-icon.png
var trayIcon []byte

func main() {
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		os.Exit(cli.Run(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(mcp.Run())
	}
	importPath := flag.String("import", "", "import hosts from a Netcatty vault export")
	flag.Parse()
	if err := mygo.App.RegisterURLScheme("netcatty"); err != nil {
		log.Printf("deep links: %v", err)
	}

	state := app.New()
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "Netcatty",
			Width:     1180,
			Height:    760,
			MinWidth:  860,
			MinHeight: 560,
			StateKey:  "main",
			Content:   ui.View(state.View),
		})
		state.Window = win
		userData, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Printf("native state directory: %v", err)
		} else {
			state.SetKnownHostsPath(filepath.Join(userData, "known_hosts"))
			if err := state.StartBridge(userData); err != nil {
				log.Printf("control bridge: %v", err)
			}
			if manager, err := plugins.Open(filepath.Join(userData, "plugins")); err != nil {
				log.Printf("plugins: %v", err)
			} else {
				state.SetPlugins(manager)
			}
			if nativeStore, err := store.Open(filepath.Join(userData, "native")); err != nil {
				log.Printf("native state: %v", err)
			} else if err := state.AttachStore(nativeStore); err != nil {
				log.Printf("native state: %v", err)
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
		installTray(state, win)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func installTray(app *app.App, win *mygo.Window) {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Show Netcatty", Click: func(*mygo.MenuItem, *mygo.Window) {
			win.Show()
			win.Focus()
		}},
		{Label: "New Local Terminal", Click: func(*mygo.MenuItem, *mygo.Window) {
			app.OpenLocalTerminal()
			win.Show()
			win.Focus()
		}},
		mygo.Separator(),
		{Label: "Quit", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "main",
		Icon:    trayIcon,
		ToolTip: "Netcatty",
		Menu:    menu,
	})
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	tray.OnClick(func() {
		win.Show()
		win.Focus()
	})
}

func installMenu(app *app.App) {
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: "File", Submenu: []*mygo.MenuItem{
			{Label: "New Local Terminal", Accelerator: "CmdOrCtrl+N", Click: func(*mygo.MenuItem, *mygo.Window) {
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
