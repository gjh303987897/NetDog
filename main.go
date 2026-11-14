package main

import (
	"flag"
	"log"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/app"
	"netcatty/internal/store"
)

func main() {
	importPath := flag.String("import", "", "import hosts from a Netcatty vault export")
	flag.Parse()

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
		mygo.Theme.OnUpdated(func() {
			win.Invalidate()
		})
		installMenu(state)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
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
