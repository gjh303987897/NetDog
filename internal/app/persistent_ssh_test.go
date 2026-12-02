package app

import (
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
)

func TestSSHPersistentTaskPanelThroughJumpHost(t *testing.T) {
	var finished atomic.Bool
	var launches atomic.Int32
	target := sshtest.StartWithTerminal(t, "target", func(_ context.Context, command string) (string, uint32) {
		switch {
		case command == "uname -s":
			return "Darwin\n", 0
		case strings.Contains(command, "__NETDOG_CPU__"):
			return "__NETDOG_HOST__\ntarget\n__NETDOG_END__\n", 0
		case strings.HasPrefix(command, "tmux new-session -d "):
			launches.Add(1)
			return "%4\n", 0
		case strings.HasPrefix(command, "tmux list-panes -s -t =netdog-"):
			if finished.Load() {
				return "netdog|%4|1|7||||\n", 0
			}
			return "netdog|%4|0|||||\n", 0
		case command == "tmux -V":
			return "tmux 3.5a\n", 0
		default:
			t.Errorf("unexpected target command: %q", command)
			return "", 1
		}
	}, func(command string, ch ssh.Channel) uint32 {
		if !strings.HasPrefix(command, "exec tmux attach-session -t =netdog-") {
			t.Errorf("opening task terminal should attach to the existing pane: %q", command)
		}
		_, _ = io.Copy(ch, ch)
		return 0
	})
	jump := sshtest.StartWithExec(t, "jump", map[string]string{
		"target.internal:22": net.JoinHostPort(target.Host.Hostname, strconv.Itoa(target.Host.Port)),
	}, func(_ context.Context, command string) (string, uint32) {
		t.Errorf("task command ran on the jump host: %q", command)
		return "", 1
	})
	host := target.Host
	host.Hostname, host.Port, host.JumpHostID = "target.internal", 22, jump.Host.ID
	a := New()
	defer a.CloseAll()
	a.Settings.VerifyHostKeys = false
	a.Settings.Language = domain.LanguageEnglish
	a.Hosts = []domain.Host{jump.Host, host}
	vault, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store = vault
	tester := ui.NewTester(a.View, 960, 640)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if err := tester.RightClick(host.Label); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("Run persistent task"); err != nil {
		t.Fatal(err)
	}
	click("Shell command")
	tester.Type("exit 7")
	click("Start task")
	waitSSHState(t, a, func() bool { return len(a.persistentSSH.records) == 1 })
	record := a.persistentSSH.records[0]
	tester.Frame()
	waitStatus := func(state domain.PersistentTaskState) {
		t.Helper()
		waitSSHState(t, a, func() bool {
			return a.persistentSSH.poll == nil && a.persistentSSH.status[record.Name].State == state
		})
		tester.Frame()
	}
	waitStatus(domain.TaskRunning)
	if !tester.HasText("Task running") {
		t.Fatal("panel did not show a running task")
	}
	click("Open terminal")
	id := a.Active
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
	a.CloseSession(id)
	tester.Frame()
	click("Keep remote session")
	finished.Store(true)
	click("Persistent sessions")
	waitStatus(domain.TaskFailed)
	if !tester.HasText("Task stopped with an error") || !tester.HasText("Exit code: 7") || launches.Load() != 1 {
		t.Fatal("panel did not show the original task failure after closing its terminal")
	}
	state, _, err := vault.Load()
	if err != nil || len(state.OpenTabs) != 0 || len(state.PersistentSSH) != 1 || state.PersistentSSH[0] != record {
		t.Fatalf("retained session was not saved: %+v, %v", state.PersistentSSH, err)
	}
}

func TestSSHPersistentSessionDiscoveryOnMobile(t *testing.T) {
	const oldSession = "netdog-82dfe067"
	server := sshtest.StartWithExec(t, "target", nil, func(_ context.Context, command string) (string, uint32) {
		switch {
		case command == "tmux list-sessions -F '#{session_name}'":
			return "personal\n" + oldSession + "\n", 0
		case strings.HasPrefix(command, "tmux list-panes -s -t ="+oldSession+" "):
			return "netdog|%6|1|0||||\n", 0
		default:
			t.Errorf("unexpected tmux query: %q", command)
			return "", 1
		}
	})
	a := New()
	defer a.CloseAll()
	a.MobileWindowOptions("android")
	a.Settings.Language = domain.LanguageEnglish
	a.Settings.VerifyHostKeys = false
	a.Hosts = []domain.Host{server.Host}
	tester := ui.NewTester(a.View, 420, 780)
	if err := tester.Click("Hosts"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Connection options for " + server.Host.Label); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Find persistent sessions"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool {
		return a.persistentSSH.scan == nil && len(a.persistentSSH.records) == 1 &&
			a.persistentSSH.records[0].Name == oldSession
	})
	tester.Frame()
	waitSSHState(t, a, func() bool {
		return a.persistentSSH.status[oldSession].State == domain.TaskCompleted
	})
	tester.Frame()
	if !tester.HasText(oldSession) || !tester.HasText("Task completed") {
		t.Fatal("mobile panel did not show the discovered completed session")
	}
}
