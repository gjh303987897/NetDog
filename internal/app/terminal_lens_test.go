//go:build !android && !ios

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/plugins/builtin"
)

func TestTerminalLensShowsCompletedCommandsAndKeepsOriginalTerminal(t *testing.T) {
	a := defaultPluginApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	term.Feed([]byte("dev$ git status\r\nOn branch demo\r\nChanges not staged for commit:\r\n\tmodified:   changed.go\r\ndev$ "))
	waitLens := func(pluginID string) {
		t.Helper()
		waitTerminalExtension(t, a, func() bool {
			view := a.extension("one").lens
			return view != nil && view.open && view.pluginID == pluginID
		})
	}
	waitLens(builtin.GitStatusID)

	tt := ui.NewTester(a.View, 1200, 780)
	tt.Frame()
	if !tt.HasText("Unstaged (1)") {
		t.Fatal("Git status group missing from the terminal Lens")
	}
	if err := tt.Click("Hide Lens"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Unstaged (1)") || a.terminals["one"] != term {
		t.Fatal("closing the Lens should restore the original terminal")
	}
	if err := tt.Click("Show Lens"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Unstaged (1)") {
		t.Fatal("could not restore the last Lens result")
	}

	term.Feed([]byte("docker ps\r\nCONTAINER ID   IMAGE   COMMAND   CREATED   STATUS   PORTS   NAMES\r\ndev$ "))
	waitLens(builtin.DockerPSID)
	tt.Frame()
	if !tt.HasText("No containers listed.") || tt.HasText("Unstaged (1)") {
		t.Fatal("the latest completed Docker command should replace the Git Lens")
	}
	a.EnablePlugin(builtin.DockerPSID, false)
	tt.Frame()
	if tt.HasText("No containers listed.") || tt.HasText("Lens") || a.terminals["one"] != term {
		t.Fatal("disabling Docker Lens should remove its view and preserve the terminal")
	}
}
