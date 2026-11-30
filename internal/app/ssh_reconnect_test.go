package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"netdog/internal/domain"
	"netdog/internal/mobileterm"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
	sshTransport "netdog/internal/transport/ssh"
)

func waitSSHState(t *testing.T, a *App, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for {
		a.stateMu.Lock()
		ok := ready()
		a.stateMu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("SSH session did not reach the expected state")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSSHReconnectThroughJumpKeepsTerminal(t *testing.T) {
	for _, platform := range []string{"desktop", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			server := sshtest.Start(t, "target", nil)
			target := server.Host
			target.Hostname, target.Port, target.JumpHostID = "target.internal", 22, "jump"
			address := func(host domain.Host) string { return net.JoinHostPort(host.Hostname, strconv.Itoa(host.Port)) }
			jump := sshtest.Start(t, "jump", map[string]string{address(target): address(server.Host)})
			path := filepath.Join(t.TempDir(), "known_hosts")
			keys := knownhosts.Line([]string{address(jump.Host)}, jump.Key) + "\n" +
				knownhosts.Line([]string{address(target)}, server.Key) + "\n"
			if err := os.WriteFile(path, []byte(keys), 0o600); err != nil {
				t.Fatal(err)
			}
			a := New()
			defer a.CloseAll()
			if platform != "desktop" {
				a.MobileWindowOptions(platform)
			}
			a.SetKnownHostsPath(path)
			a.Hosts = []domain.Host{jump.Host, target}
			a.OpenHost(target)
			id := a.Active
			var desktop desktopTerminal
			var mobile *mobileterm.Session
			var original *sshTransport.Conn
			waitSSHState(t, a, func() bool {
				original = a.sessionConns[id]
				if original == nil {
					return false
				}
				if a.mobile == nil {
					desktop = a.terminals[id]
				} else {
					mobile = a.mobile.terminals[id].session
				}
				return true
			})
			waitSSHState(t, a, func() bool {
				samples := a.sshSessions[id].latency
				return len(samples) == 2 && samples[0].State == sshTransport.LatencyMeasured &&
					samples[1].State == sshTransport.LatencyMeasured
			})
			input := func(text string) {
				if desktop != nil {
					desktop.Send([]byte(text))
				} else {
					mobile.TypeText(text)
				}
			}
			output := func() string {
				if desktop != nil {
					return desktop.Text()
				}
				var text strings.Builder
				for _, line := range mobile.Frame(0).Lines {
					for _, run := range line {
						text.WriteString(run.Text)
					}
					text.WriteByte('\n')
				}
				return text.String()
			}
			input("before-drop")
			waitSSHState(t, a, func() bool { return strings.Contains(output(), "before-drop") })
			jump.Disconnect()
			waitSSHState(t, a, func() bool {
				tab, _ := a.session(id)
				return tab.Status == domain.SessionReconnecting && a.sessionConns[id] == nil
			})
			input("discard-during-outage")
			waitSSHState(t, a, func() bool {
				tab, _ := a.session(id)
				return tab.Status == domain.SessionConnected && a.sessionConns[id] != original
			})
			waitSSHState(t, a, func() bool {
				samples := a.sshSessions[id].latency
				return len(samples) == 2 && samples[0].State == sshTransport.LatencyMeasured &&
					samples[1].State == sshTransport.LatencyMeasured && jump.KeepAlives.Load() >= 2 && server.KeepAlives.Load() >= 2
			})
			input("after-reconnect")
			waitSSHState(t, a, func() bool {
				return strings.Contains(output(), "before-drop") && strings.Contains(output(), "after-reconnect")
			})
			a.stateMu.Lock()
			unchanged := a.terminals[id] == desktop
			if a.mobile != nil {
				unchanged = a.mobile.terminals[id].session == mobile
			}
			a.stateMu.Unlock()
			if !unchanged || strings.Contains(output(), "discard-during-outage") || jump.Accepted.Load() != 2 {
				t.Fatalf("terminal or jump route changed unexpectedly, output: %q", output())
			}
		})
	}
}

func TestSSHReconnectLimitsAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		attempts    int
		seconds     int
		enable      bool
		cancel      bool
		wantMessage string
		wantDials   int32
	}{
		{"retry limit", 2, 10, true, false, "SSH retry limit reached.", 3},
		{"deadline", 10, 1, true, false, "SSH connection timed out.", 2},
		{"canceled before first retry", 5, 60, true, true, "SSH reconnection canceled.", 1},
		{"disabled", 5, 60, false, false, "SSH connection lost.", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := sshtest.Start(t, "target", nil)
			a := New()
			defer a.CloseAll()
			a.MobileWindowOptions("android")
			a.mobile.page = mobileSessions
			a.Settings.VerifyHostKeys = false
			a.Settings.SSHAutoReconnect = tc.enable
			a.Settings.SSHReconnectAttempts, a.Settings.SSHReconnectSeconds = tc.attempts, tc.seconds
			a.OpenHost(server.Host)
			id := a.Active
			waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
			if tc.name == "deadline" {
				server.StallPTY.Store(true)
			} else {
				server.RejectNew.Store(true)
			}
			server.Disconnect()
			if tc.cancel {
				waitSSHState(t, a, func() bool {
					tab, _ := a.session(id)
					return tab.Status == domain.SessionReconnecting
				})
				tester := ui.NewTester(a.View, 420, 780)
				if err := tester.Click("Cancel reconnection"); err != nil {
					t.Fatal(err)
				}
			}
			var tab domain.Session
			waitSSHState(t, a, func() bool {
				tab, _ = a.session(id)
				return tab.Status == domain.SessionClosed && a.sshSessions[id].dial == nil
			})
			if failed := tab.Error != ""; failed != !tc.cancel {
				t.Fatalf("session failure = %v (error %q), canceled = %v", failed, tab.Error, tc.cancel)
			}
			if actual := server.Accepted.Load(); actual != tc.wantDials {
				t.Fatalf("got %d SSH dials, want %d", actual, tc.wantDials)
			}
			server.RejectNew.Store(false)
			server.StallPTY.Store(false)
			tester := ui.NewTester(a.View, 420, 780)
			if !tester.HasText(a.T(tc.wantMessage)) {
				t.Fatalf("missing reconnection message %q", tc.wantMessage)
			}
			if err := tester.Click("Retry SSH"); err != nil {
				t.Fatal(err)
			}
			waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
		})
	}
}

func TestSSHReconnectRejectsChangedHostKey(t *testing.T) {
	server := sshtest.Start(t, "target", nil)
	other := sshtest.Start(t, "other-key", nil)
	path := filepath.Join(t.TempDir(), "known_hosts")
	address := net.JoinHostPort(server.Host.Hostname, strconv.Itoa(server.Host.Port))
	writeKey := func(key ssh.PublicKey) {
		t.Helper()
		if err := os.WriteFile(path, []byte(knownhosts.Line([]string{address}, key)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeKey(server.Key)
	a := New()
	defer a.CloseAll()
	a.MobileWindowOptions("android")
	a.SetKnownHostsPath(path)
	a.OpenHost(server.Host)
	id := a.Active
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
	writeKey(other.Key)
	server.Disconnect()
	waitSSHState(t, a, func() bool {
		tab, _ := a.session(id)
		return tab.Status == domain.SessionClosed && strings.Contains(tab.Error, "knownhosts: key mismatch")
	})
	if server.Accepted.Load() != 2 {
		t.Fatal("host-key mismatch did not stop automatic retries")
	}
}

func TestSSHTmuxPaneNameReusedAfterDisconnect(t *testing.T) {
	commands := make(chan string, 3)
	server := sshtest.StartWithTerminal(t, "target", func(_ context.Context, command string) (string, uint32) {
		if command == "uname -s" {
			return "Darwin\n", 0
		}
		if command != "tmux -V" {
			t.Errorf("unexpected capability probe: %q", command)
			return "", 1
		}
		return "tmux 3.6\n", 0
	}, func(command string, ch ssh.Channel) uint32 {
		commands <- command
		_, _ = io.Copy(ch, ch)
		return 0
	})
	a := New()
	defer a.CloseAll()
	a.MobileWindowOptions("ios")
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	a.Settings.VerifyHostKeys = false
	host := server.Host
	a.Hosts = []domain.Host{host}
	a.openHost(host, true)
	id := a.Active
	saved, _, err := s.Load()
	if err != nil || len(saved.OpenTabs) != 1 ||
		!regexp.MustCompile(`^netdog-[0-9a-f]{8}$`).MatchString(saved.OpenTabs[0].SSHSessionName) {
		t.Fatalf("missing saved tmux session name: %+v, %v", saved.OpenTabs, err)
	}
	want := fmt.Sprintf("exec tmux new-session -A -s %s 2>&1", saved.OpenTabs[0].SSHSessionName)
	checkCommand := func() {
		t.Helper()
		select {
		case command := <-commands:
			if command != want {
				t.Fatalf("got %q, want %q", command, want)
			}
		case <-time.After(6 * time.Second):
			t.Fatal("SSH server did not receive tmux attach request")
		}
	}
	checkCommand()
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
	server.Disconnect()
	checkCommand()
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
}

func TestSSHPersistentSessionFallsBackOnFinalTarget(t *testing.T) {
	const notice = "tmux was not found on this host. This terminal is using regular SSH."
	probes := make(chan string, 3)
	target := sshtest.StartWithTerminal(t, "target", func(_ context.Context, command string) (string, uint32) {
		if command == "uname -s" {
			return "Darwin\n", 0
		}
		probes <- command
		return "", 1
	}, func(command string, ch ssh.Channel) uint32 {
		if command != "" {
			t.Errorf("expected a normal shell request, got %q", command)
		}
		_, _ = io.Copy(ch, ch)
		return 0
	})
	jump := sshtest.StartWithExec(t, "jump", map[string]string{
		"target.internal:22": net.JoinHostPort(target.Host.Hostname, strconv.Itoa(target.Host.Port)),
	}, func(_ context.Context, command string) (string, uint32) {
		t.Errorf("tmux probe ran on the jump host: %q", command)
		return "", 1
	})
	a := New()
	defer a.CloseAll()
	a.MobileWindowOptions("android")
	a.Settings.Language = domain.LanguageEnglish
	a.Settings.VerifyHostKeys = false
	a.Settings.SSHUseTmux = true // Legacy global preference must not affect an ordinary connection.
	vault, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = vault
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "target.internal", 22, jump.Host.ID
	a.Hosts = []domain.Host{jump.Host, host}
	tester := ui.NewTester(a.View, 420, 780)
	if err := tester.Click("Hosts"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(host.Label); err != nil {
		t.Fatal(err)
	}
	id := a.Active
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
	select {
	case command := <-probes:
		t.Fatalf("ordinary SSH probed for tmux: %q", command)
	default:
	}
	a.CloseSession(id)
	if a.sshClose != nil || len(a.Sessions) != 0 {
		t.Fatal("ordinary SSH did not close directly")
	}
	if err := tester.Click("Hosts"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Connection options for " + host.Label); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Open persistent SSH session"); err != nil {
		t.Fatal(err)
	}
	id = a.Active
	waitSSHState(t, a, func() bool {
		tab, _ := a.session(id)
		return tab.Status == domain.SessionConnected && a.sshSessions[id].tmuxUnavailable
	})
	tester.Frame()
	if !tester.HasText(notice) || target.Accepted.Load() != 2 || jump.Accepted.Load() != 2 {
		t.Fatal("fallback should keep the shell connected and show a notice")
	}
	select {
	case command := <-probes:
		if command != "tmux -V" {
			t.Fatalf("unexpected capability probe: %q", command)
		}
	default:
		t.Fatal("the final target did not receive a tmux probe")
	}
	a.CloseSession(id)
	if a.sshClose != nil || len(a.Sessions) != 0 {
		t.Fatal("SSH fallback had no tmux session to clean up")
	}
}

func TestSSHPersistentSessionCloseChoices(t *testing.T) {
	var rejectCleanup atomic.Bool
	cleanups := make(chan string, 4)
	target := sshtest.StartWithTerminal(t, "target", func(_ context.Context, command string) (string, uint32) {
		if command == "uname -s" {
			return "Darwin\n", 0
		}
		if command == "tmux -V" {
			return "tmux 3.5a\n", 0
		}
		cleanups <- command
		if rejectCleanup.Load() {
			return "", 1
		}
		return "", 0
	}, func(_ string, ch ssh.Channel) uint32 {
		_, _ = io.Copy(ch, ch)
		return 0
	})
	jump := sshtest.StartWithExec(t, "jump", map[string]string{
		"target.internal:22": net.JoinHostPort(target.Host.Hostname, strconv.Itoa(target.Host.Port)),
	}, func(_ context.Context, command string) (string, uint32) {
		t.Errorf("cleanup ran on the SSH jump host: %q", command)
		return "", 1
	})
	a := New()
	defer a.CloseAll()
	a.Settings.Language = domain.LanguageEnglish
	a.Settings.VerifyHostKeys = false
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "target.internal", 22, jump.Host.ID
	a.Hosts = []domain.Host{jump.Host, host}
	tester := ui.NewTester(a.View, 960, 640)
	open := func() domain.Session {
		t.Helper()
		if err := tester.RightClick(host.Label); err != nil {
			t.Fatal(err)
		}
		if err := tester.ChooseMenuItem("Open persistent SSH session"); err != nil {
			t.Fatal(err)
		}
		id := a.Active
		waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
		tab, ok := a.session(id)
		if !ok || tab.SSHSessionName == "" {
			t.Fatal("the persistent host action did not create a named session")
		}
		return tab
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	assertNoCleanup := func() {
		t.Helper()
		select {
		case command := <-cleanups:
			t.Fatalf("unexpected remote cleanup: %q", command)
		default:
		}
	}
	kept := open()
	click("Close " + kept.Title)
	if !tester.HasText(kept.SSHSessionName) {
		t.Fatal("close dialog did not identify the affected remote session")
	}
	click("Cancel")
	if len(a.Sessions) != 1 || a.sshClose != nil {
		t.Fatal("cancel changed the open workspace")
	}
	click("Close " + kept.Title)
	click("Keep remote session")
	if len(a.Sessions) != 0 || a.sshClose != nil {
		t.Fatal("keep did not close the local tab")
	}
	assertNoCleanup()

	ended := open()
	if ended.SSHSessionName == kept.SSHSessionName {
		t.Fatal("a new persistent tab reused another tab's name")
	}
	expectCleanup := func() {
		t.Helper()
		select {
		case command := <-cleanups:
			if want := "tmux kill-session -t =" + ended.SSHSessionName; command != want {
				t.Fatalf("cleanup command = %q, want %q", command, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("target did not receive a cleanup command")
		}
	}
	rejectCleanup.Store(true)
	click("Close " + ended.Title)
	click("End remote session")
	expectCleanup()
	waitSSHState(t, a, func() bool {
		return a.sshClose != nil && a.sshClose.failed == ended.SSHSessionName && a.sessionConns[ended.ID] != nil
	})
	rejectCleanup.Store(false)
	tester.Frame()
	click("End remote session")
	expectCleanup()
	waitSSHState(t, a, func() bool { return a.sshClose == nil && len(a.Sessions) == 0 })
}

func TestSSHRemoteExitDoesNotReconnect(t *testing.T) {
	for _, code := range []uint32{0, 42, 127} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			server := sshtest.StartWithTerminal(t, "exit", nil, func(string, ssh.Channel) uint32 { return code })
			a := New()
			defer a.CloseAll()
			a.MobileWindowOptions("android")
			a.Settings.VerifyHostKeys = false
			a.OpenHost(server.Host)
			id := a.Active
			waitSSHState(t, a, func() bool {
				tab, _ := a.session(id)
				s := a.sshSessions[id]
				return tab.Status == domain.SessionClosed && tab.ExitCode != nil && *tab.ExitCode == int(code) &&
					s.dial == nil
			})
			if server.Accepted.Load() != 1 {
				t.Fatal("an explicit remote exit started a reconnect")
			}
		})
	}
}
