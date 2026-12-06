package app

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
)

func TestTerminalEncodingAppliesToFocusedDesktopPane(t *testing.T) {
	a := New()
	t.Cleanup(a.CloseAll)
	a.Settings.Language = domain.LanguageEnglish
	a.ApplyLanguage()
	a.Hosts = []domain.Host{{ID: "serial", Protocol: domain.ProtocolSerial}}
	a.Sessions = []domain.Session{
		{ID: "root", HostID: "serial", Title: "Root terminal", Status: domain.SessionConnected},
		{ID: "child", HostID: "serial", RootID: "root", Title: "Child terminal", Status: domain.SessionConnected},
	}
	a.Active = "child"
	layout := &domain.Pane{SessionID: "root"}
	domain.SplitPaneToward(&layout, "root", "child", domain.PaneRight)
	a.splitTrees["root"] = layout
	client, peer := net.Pipe()
	defer peer.Close()
	if !a.attachDesktopTerminal("child", client) {
		t.Fatal("could not attach terminal")
	}
	tester := ui.NewTester(a.View, 1320, 800)
	if err := tester.RightClick("Root terminal"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("Character encoding", "Windows-1252"); err != nil {
		t.Fatal(err)
	}
	if a.Sessions[0].Encoding != domain.TerminalUTF8 || a.Sessions[1].Encoding != domain.TerminalWindows1252 {
		t.Fatalf("encoding changed on the wrong pane: %+v", a.Sessions)
	}
	_ = peer.SetDeadline(time.Now().Add(3 * time.Second))
	term := a.terminals["child"]
	term.Send([]byte("€"))
	var wire [1]byte
	if _, err := io.ReadFull(peer, wire[:]); err != nil || wire[0] != 0x80 {
		t.Fatalf("serial peer received %x, want 80 (%v)", wire, err)
	}
	if _, err := io.WriteString(peer, "caf\xe9"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool { return strings.Contains(term.Text(), "café") })
}

func TestTerminalEncodingSSHMenuAndReconnect(t *testing.T) {
	for _, platform := range []string{"desktop", "android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			received := make(chan string, 2)
			server := sshtest.StartWithTerminal(t, "Encoding host", nil, func(_ string, ch ssh.Channel) uint32 {
				var input [4]byte
				if _, err := io.ReadFull(ch, input[:]); err != nil {
					return 1
				}
				received <- string(input[:])
				// Include a color sequence and a character split across writes.
				for _, part := range []string{"\x1b[32m\xd6", "\xd0\xce\xc4\x1b[0m\r\n"} {
					_, _ = io.WriteString(ch, part)
				}
				_, _ = io.Copy(io.Discard, ch)
				return 0
			})
			vault, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			a := New()
			t.Cleanup(a.CloseAll)
			width, height := 1000, 700
			if platform != "desktop" {
				a.MobileWindowOptions(platform)
				width, height = 420, 840
			}
			if err := a.AttachStore(vault); err != nil {
				t.Fatal(err)
			}
			a.Settings.Language = domain.LanguageEnglish
			a.ApplyLanguage()
			a.Settings.VerifyHostKeys = false // Loopback fixture with an ephemeral host key.
			a.Hosts = []domain.Host{server.Host}
			a.OpenHost(server.Host)
			id := a.Active
			waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
			tt := ui.NewTester(a.View, width, height)
			openMenu := func() {
				t.Helper()
				var err error
				if a.mobile == nil {
					err = tt.RightClick(server.Host.Label)
				} else {
					err = tt.Click("Switch session")
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			openMenu()
			if err := tt.ChooseMenuItem("Character encoding", "GBK"); err != nil {
				t.Fatal(err)
			}
			saved, _, err := vault.Load()
			if err != nil || len(saved.OpenTabs) != 1 || saved.OpenTabs[0].Encoding != domain.TerminalGBK {
				t.Fatalf("encoding selection was not saved: %+v, %v", saved.OpenTabs, err)
			}
			desktop, mobile := a.terminals[id], (*mobileTerminal)(nil)
			if a.mobile != nil {
				mobile = a.mobile.terminals[id]
			}
			send := func() {
				t.Helper()
				if mobile != nil {
					mobile.session.TypeText("中文")
				} else {
					desktop.Send([]byte("中文"))
				}
				select {
				case got := <-received:
					if got != "\xd6\xd0\xce\xc4" {
						t.Fatalf("SSH peer received % x, want GBK", got)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("no input received by SSH peer")
				}
			}
			history := func() string {
				if mobile != nil {
					return string(mobile.session.History())
				}
				return desktop.Text()
			}
			send()
			waitSSHState(t, a, func() bool { return strings.Contains(history(), "中文") })
			a.stateMu.Lock()
			original := a.sessionConns[id]
			a.stateMu.Unlock()
			server.Disconnect()
			waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil && a.sessionConns[id] != original })
			send()
			waitSSHState(t, a, func() bool { return strings.Count(history(), "中文") >= 2 })
			openMenu()
			if err := tt.ChooseMenuItem("Character encoding", "UTF-8"); err != nil {
				t.Fatal(err)
			}
			tab, _ := a.session(id)
			if tab.Encoding != domain.TerminalUTF8 {
				t.Fatalf("could not restore default encoding: %q", tab.Encoding)
			}
		})
	}
}
