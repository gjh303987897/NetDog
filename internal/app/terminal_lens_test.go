//go:build !android && !ios

package app

import (
	"strings"
	"testing"

	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/terminaloutput"
)

func TestDesktopCommandOutputIsDrawnOnItsOwnRows(t *testing.T) {
	a, conn := testFileManagerApp(t, t.TempDir())
	a.WindowOptions("linux")
	id := a.Active
	term := a.terminals[id].(*terminal.Terminal)
	a.watchTerminalExtensions(id, term, func() []terminaloutput.ScreenRow { return terminalScreenRows(term) })
	a.requestPaneFocus(id)
	tt := ui.NewTester(a.View, 1200, 780)
	viewport, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("terminal missing")
	}
	cols, rows := term.Size()
	if _, err := conn.writer.Write([]byte("root@host:~/service# ls\r\ncalibre  freshRSS  navidrome\r\nroot@host:~/service# ")); err != nil {
		t.Fatal(err)
	}
	waitTerminalExtension(t, a, func() bool { return len(a.extension(id).inline.rows) == 1 })
	tt.Frame()
	binding := a.shortcuts()[domain.ShortcutTerminalOutput]
	assertInlinePainting(t, tt, viewport, func() { pressShortcut(tt, binding) }, 1)
	if w, h := term.Size(); w != cols || h != rows {
		t.Fatalf("formatting resized the terminal from %dx%d to %dx%d", cols, rows, w, h)
	}
	if !strings.Contains(term.Text(), "calibre  freshRSS  navidrome") {
		t.Fatal("formatting changed the underlying terminal history")
	}

	tt.Type("ls -al")
	waitShortcutInput(t, conn, "ls -al")
	name := strings.Repeat("研究报告-", cols/9+1) + "draft.pdf"
	term.Feed([]byte("ls -al\r\ntotal 4\r\ndrwxr-xr-x 2 root root 4096 Dec 1 10:21 calibre\r\n-rw-r--r-- 1 root root 12 Dec 1 10:21 " + name + "\r\nroot@host:~/service# "))
	decorated := 0
	waitTerminalExtension(t, a, func() bool {
		decorated = len(a.extension(id).inline.rows)
		for _, row := range a.extension(id).inline.rows {
			if row.directory != nil && row.directory.part > 0 && row.directory.entry != nil && row.directory.entry.Name == name {
				return true
			}
		}
		return false
	})
	tt.Frame()
	assertInlinePainting(t, tt, viewport, func() { pressShortcut(tt, binding) }, decorated)

	term.Feed([]byte("df -lh\r\nFilesystem Size Used Avail Use% Mounted on\r\n/dev/vda1 20G 19G 1G 95% /\r\nroot@host:~/service# "))
	waitTerminalExtension(t, a, func() bool {
		for _, row := range a.extension(id).inline.rows {
			if row.command == "df" && row.percent == 95 {
				return true
			}
		}
		return false
	})
	tt.Frame()
	assertInlinePainting(t, tt, viewport, func() { pressShortcut(tt, binding) }, decorated+2)
	term.Feed([]byte("\x1b[?1049hFull screen\r\ncalibre  freshRSS  navidrome"))
	tt.Frame()
	formatted := tt.Image()
	pressShortcut(tt, binding)
	if got := countChangedTerminalRows(formatted, tt.Image(), viewport); got != 0 {
		t.Fatalf("alternate screen changed in %d rows when toggling formatting", got)
	}
}

func TestDesktopTerminalHistoryUsesCurrentScrollPosition(t *testing.T) {
	a, _ := testFileManagerApp(t, t.TempDir())
	id := a.Active
	term := a.terminals[id].(*terminal.Terminal)
	a.watchTerminalExtensions(id, term, func() []terminaloutput.ScreenRow { return terminalScreenRows(term) })
	tt := ui.NewTester(a.View, 1100, 780)
	viewport, _ := tt.Find("Terminal")
	term.Feed([]byte("dev$ ls\r\nfile-from-history  folder\r\ndev$ "))
	waitTerminalExtension(t, a, func() bool { return len(a.extension(id).inline.rows) == 1 })
	_, rows := term.Size()
	term.Feed([]byte("echo lines\r\n" + strings.Repeat("another line\r\n", rows+3) + "dev$ "))
	tt.Frame()
	tt.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 0, -10000)
	tt.Frame()
	assertInlinePainting(t, tt, viewport, func() {
		a.toggleTerminalOutput(id)
		tt.Frame()
	}, 1)
}
