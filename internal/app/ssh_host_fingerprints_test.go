package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/sshtest"
)

func TestHostFingerprintsPage(t *testing.T) {
	server := sshtest.Start(t, "Office gateway", nil)
	fingerprint := ssh.FingerprintSHA256(server.Key)
	for _, platform := range []struct {
		name          string
		os            string
		width, height int
	}{
		{"desktop", "", 1070, 680},
		{"Android phone", "android", 320, 620},
		{"iPad", "ios", 1000, 768},
	} {
		t.Run(platform.name, func(t *testing.T) {
			a := New()
			t.Cleanup(a.CloseAll)
			path := filepath.Join(t.TempDir(), "known_hosts")
			a.SetKnownHostsPath(path)
			a.Settings.Language = domain.LanguageEnglish
			a.Settings.VerifyHostKeys = true
			a.Hosts = []domain.Host{server.Host}
			line := knownhosts.Line([]string{sshEndpoint(server.Host)}, server.Key)
			if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if platform.os == "" {
				a.Section = SectionKnownHosts
			} else {
				a.MobileWindowOptions(platform.os)
				if platform.os == "android" {
					a.showMobilePage(mobileHosts)
				}
			}
			tester := ui.NewTesterWith(a.View, platform.width, platform.height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			click := func(label string) {
				t.Helper()
				if err := tester.Click(a.T(label)); err != nil {
					t.Fatal(err)
				}
			}
			previousSection := a.Section
			click(hostFingerprintsTitle)
			if a.Section != SectionHostFingerprints || !tester.HasText(server.Host.Label) || !tester.HasText(fingerprint) {
				t.Fatal("fingerprint page missing the trusted record")
			}
			click("Search fingerprints")
			tester.Type("no such server")
			if tester.HasText(fingerprint) || !tester.HasText(a.T("No matching fingerprints.")) {
				t.Fatal("search did not filter the fingerprint")
			}
			a.hostFingerprints.query = "office ed25519"
			tester.Frame()
			if !tester.HasText(fingerprint) {
				t.Fatal("search did not match the host label and key algorithm")
			}
			click("Copy fingerprint")
			if tester.Clipboard() != fingerprint {
				t.Fatalf("clipboard = %q", tester.Clipboard())
			}
			click("Forget fingerprint")
			if _, ok := tester.AccessByRole(ui.RoleDialog, a.T("Remove trust for this SSH key?")); !ok {
				t.Fatal("forget did not request confirmation")
			}
			click("Cancel")
			if entries, err := store.ListSSHHostKeys(path); err != nil || len(entries) != 1 {
				t.Fatalf("cancel changed trust records: %v, %v", entries, err)
			}
			click("Forget fingerprint")
			click("Remove trust")
			if !tester.HasText(a.T("No SSH host fingerprints saved.")) {
				t.Fatal("fingerprint still visible after removal")
			}
			if entries, err := store.ListSSHHostKeys(path); err != nil || len(entries) != 0 || len(a.Hosts) != 1 {
				t.Fatalf("removal persisted incorrectly: %v, %v", entries, err)
			}
			click("Back")
			if a.Section != previousSection || !tester.HasText(a.T("Known Hosts")) {
				t.Fatal("back did not return to hosts")
			}
		})
	}
}
