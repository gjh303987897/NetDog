//go:build !android && !ios

package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func TestDesktopComposePSUsesTheTerminalViewport(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	a.WindowOptions("linux")
	id := a.Active
	term := a.terminals[id]
	a.watchTerminalExtensions(id, term)
	a.requestPaneFocus(id)
	tt := ui.NewTester(a.View, 900, 780)
	original, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("original terminal is missing")
	}
	cols, rows := term.Size()
	if _, err := conn.writer.Write([]byte(composePSFixture)); err != nil {
		t.Fatal(err)
	}
	waitTerminalExtension(t, a, func() bool {
		view := a.terminalExtensions[id].lens
		return view != nil && view.Compose != nil
	})
	tt.Frame()
	assertComposeOutput(t, tt, original)
	if w, h := term.Size(); w != cols || h != rows {
		t.Fatalf("formatting resized the PTY from %dx%d to %dx%d", cols, rows, w, h)
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Unhealthy ·") || !strings.Contains(term.Text(), "Up 2 seconds (unhealthy)") {
		t.Fatal("returning to the original terminal lost the raw Compose table")
	}
	pressShortcut(tt, a.shortcuts()[domain.ShortcutTerminalOutput])
	assertComposeOutput(t, tt, original)
	tt.Type("q")
	if tt.HasText("Unhealthy ·") || a.terminals[id] != term {
		t.Fatal("typing did not return to the same terminal")
	}
	waitShortcutInput(t, conn, "q")
}

func TestTerminalLensShowsCompletedCommandsAndKeepsOriginalTerminal(t *testing.T) {
	a := terminalOutputApp(t)
	term := extensionTerminal(t, a, "one")
	a.watchTerminalExtensions("one", term)
	tt := ui.NewTester(a.View, 1200, 780)
	original, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("original terminal is missing")
	}
	cols, rows := term.Size()
	term.Feed([]byte("dev$ git status\r\nOn branch demo\r\nChanges not staged for commit:\r\n\tmodified:   changed.go\r\ndev$ "))
	waitLens := func(title string) {
		t.Helper()
		waitTerminalExtension(t, a, func() bool {
			view := a.extension("one").lens
			return view != nil && view.open && view.Title == title
		})
	}
	waitLens("git status")

	tt.Frame()
	if !tt.HasText("Unstaged (1)") {
		t.Fatal("Git status group missing from the terminal Lens")
	}
	formatted, ok := tt.Find("Formatted terminal output")
	newCols, newRows := term.Size()
	if !ok || original != formatted || cols != newCols || rows != newRows {
		t.Fatalf("formatted output did not take over the original viewport without resizing the PTY: terminal=%+v formatted=%+v, grid=%dx%d => %dx%d", original, formatted, cols, rows, newCols, newRows)
	}
	if err := tt.Click("Show original terminal"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Unstaged (1)") || a.terminals["one"] != term {
		t.Fatal("closing the Lens should restore the original terminal")
	}
	chooseTabMenuItem(t, tt, "Local Terminal", "Show Lens")
	if !tt.HasText("Unstaged (1)") {
		t.Fatal("could not restore the last Lens result")
	}

	term.Feed([]byte("docker ps\r\nCONTAINER ID   IMAGE   COMMAND   CREATED   STATUS   PORTS   NAMES\r\ndev$ "))
	waitLens("docker ps")
	tt.Frame()
	if !tt.HasText("No containers listed.") || tt.HasText("Unstaged (1)") {
		t.Fatal("the latest completed Docker command should replace the Git Lens")
	}
	term.Feed([]byte("\x1b[?1049hFull-screen program"))
	waitTerminalExtension(t, a, func() bool { return a.extension("one").lens == nil })
	tt.Frame()
	if _, ok := tt.Find("Formatted terminal output"); ok {
		t.Fatal("a stale result hid the full-screen program")
	}
	_ = a.SetTerminalOutputEnabled(false)
	tt.Frame()
	if tt.HasText("No containers listed.") || tt.HasText("Lens") || a.terminals["one"] != term {
		t.Fatal("disabling formatted output should remove its view and preserve the terminal")
	}
}
