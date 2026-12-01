package app

import (
	"strings"
	"testing"
	"time"

	terminal "github.com/egoist/mygo/netdogterm"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func TestLocalTerminalRunsShell(t *testing.T) {
	app := New()
	local := domain.Host{ID: "local", Label: "Local Terminal", Protocol: domain.ProtocolLocal}
	app.OpenHost(local)
	if len(app.Sessions) != 1 {
		t.Fatalf("sessions = %d", len(app.Sessions))
	}
	term := app.terminals[app.Sessions[0].ID]
	if term == nil {
		t.Fatal("terminal was not created")
	}
	defer term.Close()

	tt := ui.NewTester(app.View, 1000, 680)
	tt.Frame()
	tt.Type("printf 'native-ok\\n'")
	tt.Key(0, ui.KeyEnter)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if strings.Contains(term.Text(), "native-ok") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("terminal output = %q", term.Text())
}

func TestTerminalUsesDarkTheme(t *testing.T) {
	term, err := terminal.New(terminal.Options{Theme: terminal.DarkTheme()})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	tt := ui.NewTesterWith(func(c *ui.Context) {
		terminal.View(c, term).Fill()
	}, 640, 400, ui.TesterOptions{Dark: true})
	tt.Frame()
	img := tt.Image()
	r, _, _, _ := img.At(320, 200).RGBA()
	if r >= 0x8000 {
		t.Fatalf("terminal background is light: red=%#x", r)
	}
}
