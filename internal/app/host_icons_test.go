package app

import (
	"context"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
)

func TestHostIconEditorAndList(t *testing.T) {
	for _, platform := range []string{"desktop", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			a := New()
			defer a.CloseAll()
			width := 1160
			if platform != "desktop" {
				a.MobileWindowOptions(platform)
				width = 420
			}
			if err := a.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			a.Settings.Language = domain.LanguageChinese
			a.BeginNewHost()
			a.hostDraft.Label = "Build server"
			a.hostDraft.Hostname = "build.internal"
			tt := ui.NewTester(a.View, width, 800)
			if !tt.HasText("主机图标") {
				t.Fatal("translated host icon selector is missing")
			}
			for _, label := range []string{"自动", "Debian", "保存"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			assertHostIconDescription(t, tt, "Build server", "Debian")

			restored := New()
			defer restored.CloseAll()
			if err := restored.AttachStore(s); err != nil {
				t.Fatal(err)
			}
			restored.EditHost(restored.Hosts[0].ID)
			editor := ui.NewTester(restored.View, 1160, 800)
			if !editor.HasText("Debian") || restored.hostDraft.OSOverride != domain.HostOSDebian {
				t.Fatal("selected icon was not restored in the editor")
			}
		})
	}
}

func assertHostIconDescription(t *testing.T, tt *ui.Tester, host, os string) {
	t.Helper()
	node, ok := tt.Access(host)
	if !ok || (node.Description != os && !strings.HasSuffix(node.Description, "\n"+os)) {
		t.Fatalf("host %q has system description %q, want %q (found=%v)", host, node.Description, os, ok)
	}
}

func TestHostOSProbeThroughJump(t *testing.T) {
	var jumpProbes atomic.Int32
	target := sshtest.StartWithExec(t, "target", nil, func(_ context.Context, command string) (string, uint32) {
		switch {
		case command == "uname -s":
			return "Linux\n", 0
		case strings.HasPrefix(command, "cat /etc/os-release"):
			return "ID=debian\n", 0
		default:
			return "", 127
		}
	})
	savedTarget := target.Host
	savedTarget.Hostname, savedTarget.Port, savedTarget.JumpHostID, savedTarget.OS = "target.internal", 22, "jump", "linux"
	address := func(host domain.Host) string { return net.JoinHostPort(host.Hostname, strconv.Itoa(host.Port)) }
	jump := sshtest.StartWithExec(t, "jump", map[string]string{address(savedTarget): address(target.Host)},
		func(_ context.Context, _ string) (string, uint32) {
			jumpProbes.Add(1)
			return "Darwin\n", 0
		})

	a := New()
	defer a.CloseAll()
	a.MobileWindowOptions("android")
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	a.Settings.VerifyHostKeys = false
	a.Hosts = []domain.Host{jump.Host, savedTarget}
	a.OpenHost(savedTarget)
	waitSSHState(t, a, func() bool { return a.Hosts[1].DetectedOS == domain.HostOSDebian })
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Hosts[1].IconOS("windows") != domain.HostOSDebian || jumpProbes.Load() != 0 {
		t.Fatal("icon detection did not use the final SSH target")
	}
	tt := ui.NewTester(a.View, 420, 800)
	if err := tt.Click(a.T("Hosts")); err != nil {
		t.Fatal(err)
	}
	assertHostIconDescription(t, tt, savedTarget.Label, "Debian")

	// Editing a jump may send the same private address to another machine.
	a.EditHost(jump.Host.ID)
	a.hostDraft.Port++
	if err := a.SaveHostEditor(); err != nil {
		t.Fatal(err)
	}
	if a.Hosts[1].DetectedOS != "" {
		t.Fatal("the old target's detected icon survived a route change")
	}
}
