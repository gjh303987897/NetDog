package app

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

func pickSessionTab(t *testing.T, tt *ui.Tester, a *App, title string) {
	t.Helper()
	if a.mobile == nil {
		if err := tt.Click(title); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := tt.Click(a.T("Switch session")); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(title); err != nil {
			t.Fatal(err)
		}
	}
	tt.Frame()
}

func TestSplitFocusFollowsTerminalInput(t *testing.T) {
	app := New()
	app.OpenLocalTerminal()
	defer app.CloseAll()
	root := app.Active
	tt := ui.NewTester(app.View, 1000, 680)
	app.SplitSession(root, domain.SplitVertical)
	child := app.Active
	tt.Frame()
	if app.Active != child {
		t.Fatalf("new split lost focus: active=%q child=%q", app.Active, child)
	}
	rect, ok := tt.Find("Terminal")
	if !ok {
		t.Fatal("root terminal is missing")
	}
	tt.ClickAt(rect.X+10, rect.Y+10)
	if app.Active != root {
		t.Fatalf("click did not activate root terminal: %q", app.Active)
	}
}

func TestCloseWorkspaceSelectsNeighborOfFocusedChild(t *testing.T) {
	for _, neighbor := range []bool{false, true} {
		app := New()
		app.Sessions = []domain.Session{{ID: "a"}, {ID: "b", RootID: "a"}}
		if neighbor {
			app.Sessions = append(app.Sessions, domain.Session{ID: "c"})
		}
		app.Active = "b"
		app.splitTrees["a"] = &domain.Pane{Direction: domain.SplitVertical, Percent: 50, Children: []*domain.Pane{{SessionID: "a"}, {SessionID: "b"}}}
		app.CloseSession("a")
		want := ""
		if neighbor {
			want = "c"
		}
		if app.Active != want || len(app.splitTrees) != 0 {
			t.Fatalf("neighbor=%v active=%q layouts=%+v", neighbor, app.Active, app.splitTrees)
		}
	}
}

func TestLateConnectionIsClosedAfterTabRemoval(t *testing.T) {
	app := New()
	conn, peer := net.Pipe()
	defer conn.Close()
	defer peer.Close()
	app.openConnection("removed-tab", conn)
	_ = peer.SetWriteDeadline(time.Now().Add(time.Second))
	_, err := peer.Write([]byte("should not reach a terminal"))
	if !errors.Is(err, io.ErrClosedPipe) || len(app.terminals) != 0 {
		t.Fatalf("late connection err=%v terminals=%d", err, len(app.terminals))
	}
}

func TestUnknownProtocolDoesNotFallBackToSSH(t *testing.T) {
	app := New()
	app.OpenHost(domain.Host{ID: "unknown", Protocol: "unknown", Hostname: "127.0.0.1"})
	if len(app.Sessions) != 1 || app.Sessions[0].Status != domain.SessionClosed || !strings.Contains(app.Sessions[0].Error, "Unsupported protocol") {
		t.Fatalf("sessions = %+v", app.Sessions)
	}
}

func TestTelnetConnectionTestDoesNotUseSSH(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.Copy(io.Discard, conn)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	app := New()
	host := domain.Host{Protocol: domain.ProtocolTelnet, Hostname: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	status, err := app.testHostConnection(ctx, host, "", true)
	if err != nil || !strings.Contains(status.Text("en"), "Telnet") {
		t.Fatalf("status=%q err=%v", status, err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("connection test did not release its transport")
	}
}

func TestExternalConnectionTestReportsMissingClient(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	app := New()
	for _, protocol := range []domain.Protocol{domain.ProtocolMosh, domain.ProtocolET} {
		_, err := app.testHostConnection(context.Background(), domain.Host{Protocol: protocol, Hostname: "example.net"}, "", true)
		if err == nil || !strings.Contains(err.Error(), "install") {
			t.Fatalf("%s: %v", protocol, err)
		}
	}
}
