package app

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh/knownhosts"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
)

func TestVNCListSavesAndUsesPasswordAfterRelaunch(t *testing.T) {
	// A fixed RFB password-auth test vector for "vnc-pass" and "0123456789ABCDEF".
	expected := []byte{0xec, 0x5a, 0x87, 0x28, 0x56, 0xbe, 0x08, 0x2c, 0x2e, 0x33, 0x7d, 0xc8, 0x7a, 0x8a, 0x9b, 0x56}
	endpoint, _ := startDesktopTestServer(t, expected)
	hostname, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	vault, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	if err := a.AttachStore(vault); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 860, 560)
	for _, label := range []string{"VNC", "Add VNC"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if a.hostDraft.Protocol != domain.ProtocolVNC || a.hostDraft.Port != 5900 {
		t.Fatal("the VNC editor did not use VNC defaults")
	}
	a.hostDraft.Hostname = hostname
	a.hostDraft.Port, _ = strconv.Atoi(port)
	a.hostDraft.Label = "Saved screen"
	tt.Frame()
	password, ok := tt.AccessByRole(ui.RoleTextField, "VNC password")
	if !ok || password.Offscreen {
		t.Fatal("the VNC password field is not available")
	}
	tt.ClickAt(password.Bounds.X+password.Bounds.W/2, password.Bounds.Y+password.Bounds.H/2)
	tt.Type("vnc-pass")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if a.hostEditor || !tt.HasText("Saved screen") {
		t.Fatal("saving did not return to the VNC list")
	}

	restarted := New()
	t.Cleanup(restarted.CloseAll)
	if err := restarted.AttachStore(vault); err != nil {
		t.Fatal(err)
	}
	tt = ui.NewTester(restarted.View, 860, 560)
	if !tt.HasText("Saved VNC connections") {
		t.Fatal("the saved VNC connection has no group in Services")
	}
	if err := tt.Click("Saved screen"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, restarted, func() bool {
		return len(restarted.Sessions) == 1 && restarted.Sessions[0].Status == domain.SessionConnected
	})
	if restarted.Sessions[0].Desktop != domain.ProtocolVNC {
		t.Fatal("the saved connection did not open a VNC tab")
	}
}

func TestNativeDesktopOpensFromMobileServicesThroughSSH(t *testing.T) {
	served, input := startDesktopTestServer(t, nil)
	host := domain.NormalizeHost(domain.Host{ID: "viewer", Label: "Lab screen", Hostname: "desktop.internal", Protocol: domain.ProtocolVNC})
	jump := sshtest.Start(t, "jump", map[string]string{host.Address(): served})
	host.JumpHostID = jump.Host.ID
	known := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{fmt.Sprintf("%s:%d", jump.Host.Hostname, jump.Host.Port)}, jump.Key)
	if err := os.WriteFile(known, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := New()
	a.MobileWindowOptions("android")
	a.knownHostsPath, a.Settings.VerifyHostKeys = known, true
	a.Settings.Language = domain.LanguageEnglish
	a.Hosts = []domain.Host{jump.Host, host}
	t.Cleanup(a.CloseAll)
	tt := ui.NewTester(a.View, 390, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !tt.HasText("Saved VNC connections") {
		t.Fatal("the saved VNC connection has no group in mobile Services")
	}
	click("Lab screen")
	waitSSHState(t, a, func() bool {
		d := a.remoteDesktops[a.Active]
		return d != nil && (d.run.frames.Load() != nil || d.bitmap != nil)
	})
	tt.Frame()
	if a.mobile.page != mobileSessions || len(a.Sessions) != 1 || a.Sessions[0].Desktop != domain.ProtocolVNC || len(a.mobile.terminals) != 0 {
		t.Fatal("saved VNC host did not open the native viewer")
	}
	if len(a.recent.history) != 1 || a.recent.history[0] != hostConnectionRef(host) {
		t.Fatalf("recent connections should contain the VNC target: %v", a.recent.history)
	}
	if tt.HasText("SFTP") {
		t.Fatal("terminal actions should not show in a remote desktop session")
	}
	bounds, ok := tt.Find("Remote desktop screen")
	if !ok || bounds.W < 150 || bounds.H < 200 {
		t.Fatalf("remote desktop has no usable canvas: %v", bounds)
	}
	x, y := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
	tt.Pinch(x, y, 2)
	if a.remoteDesktops[a.Active].controls.zoom != 2 {
		t.Fatal("pinch did not zoom the desktop image")
	}
	tt.ClickAt(x, y)
	deadline := time.After(3 * time.Second)
down:
	for _, buttons := range []byte{1, 0} {
		for {
			select {
			case message := <-input:
				if buttons == 1 && message[1] == 0 { // Hover before the press.
					continue
				}
				if message[1] != buttons || binary.BigEndian.Uint16(message[2:]) != 1 || binary.BigEndian.Uint16(message[4:]) != 1 {
					t.Fatalf("unexpected VNC pointer input after zoom: %x", message)
				}
				continue down
			case <-deadline:
				t.Fatal("the viewer did not send the pointer event through SSH")
			}
		}
	}
	click("Full screen")
	if !tt.HasText("Exit full screen") {
		t.Fatal("immersive viewer lost the exit control")
	}
	click("Close session")
	waitSSHState(t, a, func() bool { return len(a.remoteDesktops) == 0 && jump.Active.Load() == 0 })
}

func startDesktopTestServer(t *testing.T, expectedPasswordResponse []byte) (string, <-chan []byte) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	input := make(chan []byte, 8)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(6 * time.Second))
		read := func(n int) bool {
			_, err := io.CopyN(io.Discard, conn, int64(n))
			return err == nil
		}
		write := func(data []byte) bool { _, err := conn.Write(data); return err == nil }
		var init [24]byte
		init[1], init[3] = 2, 2
		var encodings [4]byte
		security := byte(1)
		if expectedPasswordResponse != nil {
			security = 2
		}
		var selected [1]byte
		if !write([]byte("RFB 003.008\n")) || !read(12) || !write([]byte{1, security}) {
			return
		}
		if _, err := io.ReadFull(conn, selected[:]); err != nil || selected[0] != security {
			return
		}
		if security == 2 {
			var response [16]byte
			if !write([]byte("0123456789ABCDEF")) {
				return
			}
			if _, err := io.ReadFull(conn, response[:]); err != nil || !bytes.Equal(response[:], expectedPasswordResponse) {
				return
			}
		}
		if !write(make([]byte, 4)) || !read(1) || !write(init[:]) || !read(20) {
			return
		}
		if _, err := io.ReadFull(conn, encodings[:]); err != nil || !read(int(encodings[3])*4) || !read(10) {
			return
		}
		frame := []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 2, 0, 2, 0, 0, 0, 0,
			42, 100, 200, 0, 42, 100, 200, 0, 42, 100, 200, 0, 42, 100, 200, 0}
		if !write(frame) {
			return
		}
		for {
			message := make([]byte, 6)
			if _, err := io.ReadFull(conn, message[:1]); err != nil {
				return
			}
			if message[0] == 3 {
				if !read(9) {
					return
				}
				continue
			}
			if _, err := io.ReadFull(conn, message[1:]); err != nil || message[0] != 5 {
				return
			}
			select {
			case input <- message:
			case <-t.Context().Done():
				return
			}
		}
	}()
	return listener.Addr().String(), input
}
