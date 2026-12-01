package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/keytest"
)

func TestHostPrivateKeyFileRequiresPassphrase(t *testing.T) {
	fixture := keytest.New(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(file, []byte(fixture.Encrypted), 0o600); err != nil {
		t.Fatal(err)
	}
	vault, err := store.Open(filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	if err := a.AttachStore(vault); err != nil {
		t.Fatal(err)
	}
	a.BeginNewHost()
	a.hostDraft.Hostname = "server.example"
	a.hostDraft.Password = "account password"
	a.hostDraft.IdentityFileID, a.hostDraft.Passphrase = "old-key", "old passphrase"
	tt := ui.NewTester(a.View, 1000, 950)
	if _, ok := tt.Find("Choose private key file"); !ok {
		t.Fatal("private key file button is missing")
	}
	awaitKeyImport(t, a.chooseHostKeyFileWith(func() ([]string, error) { return []string{file}, nil }))
	tt.Frame()
	if a.hostDraft.PrivateKey != fixture.Encrypted || a.hostDraft.Passphrase != "" || a.hostDraft.IdentityFileID != "" ||
		!tt.HasText("id_ed25519") {
		t.Fatal("import did not replace the previous key and clear its passphrase")
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "Key passphrase"); !ok || !field.Password {
		t.Fatal("encrypted file needs a masked input for its passphrase")
	}
	if err := tt.Click("Test connection"); err != nil {
		t.Fatal(err)
	}
	if a.hostTesting || !a.hostTestFailed || a.hostTestStatus.Source != domain.ErrKeyPassphraseRequired.Error() {
		t.Fatal("connection test accepted an account password as the key passphrase")
	}
	for _, attempt := range []struct {
		passphrase string
		wantError  error
	}{{"", domain.ErrKeyPassphraseRequired}, {"wrong", domain.ErrKeyPassphraseInvalid}} {
		a.hostDraft.Passphrase = attempt.passphrase
		if err := tt.Click("Save"); err != nil {
			t.Fatal(err)
		}
		if len(a.Hosts) != 0 || !a.hostEditor || !errors.Is(a.hostKey.err, attempt.wantError) {
			t.Fatal("invalid passphrase saved the host or closed the editor")
		}
	}
	a.hostDraft.Passphrase = ""
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, "Key passphrase")
	if !ok {
		t.Fatal("failed validation hid the passphrase input")
	}
	tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tt.Type(fixture.Passphrase)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	state, _, err := vault.Load()
	if err != nil || len(state.Hosts) != 1 || state.Hosts[0].PrivateKey != fixture.Encrypted ||
		state.Hosts[0].Passphrase != "" || state.Hosts[0].PassphraseMode != domain.PassphraseAlwaysAsk || state.Hosts[0].Password != "account password" {
		t.Fatal("imported private key, passphrase and account password were not saved correctly")
	}
}

func TestHostWithManagedKeyUsesIdentityPolicy(t *testing.T) {
	fixture := keytest.New(t)
	a := New()
	a.Keys = []domain.SSHKey{{ID: "deploy", Label: "Deploy key", PrivateKey: fixture.Encrypted,
		Encryption: domain.KeyEncrypted, PassphraseMode: domain.PassphraseAlwaysAsk}}
	a.BeginNewHost()
	a.hostDraft.Hostname = "server.example"
	a.setHostKey("deploy", "", "")
	if err := a.SaveHostEditor(); err != nil {
		t.Fatal(err)
	}
	host := a.Hosts[0]
	if host.IdentityFileID != "deploy" || host.PrivateKey != "" || host.Passphrase != "" {
		t.Fatal("host did not save just its keychain reference")
	}
	route, err := a.sshRoute(host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := route[0].SSHSigner(t.Context(), false); !errors.Is(err, errSSHUnlockRequired) {
		t.Fatalf("background authentication should wait for unlock: %v", err)
	}
}

func TestHostPrivateKeyPickerKeepsNewMobileDraft(t *testing.T) {
	fixture := keytest.New(t)
	file := filepath.Join(t.TempDir(), "id_ed25519.pub")
	if err := os.WriteFile(file, []byte(fixture.Public), 0o600); err != nil {
		t.Fatal(err)
	}
	a := New()
	a.MobileWindowOptions("ios")
	a.BeginNewHost()
	a.hostDraft.PrivateKey = fixture.Private
	awaitKeyImport(t, a.chooseHostKeyFileWith(func() ([]string, error) { return []string{file}, nil }))
	if a.hostDraft.PrivateKey != fixture.Private || !errors.Is(a.hostKey.err, domain.ErrInvalidSSHPrivateKey) {
		t.Fatal("public key file replaced the private key or went unreported")
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the temporary file from the mobile picker was not removed")
	}

	file = filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(file, []byte(fixture.Encrypted), 0o600); err != nil {
		t.Fatal(err)
	}
	picked := make(chan struct{})
	result := a.chooseHostKeyFileWith(func() ([]string, error) {
		<-picked
		return []string{file}, nil
	})
	a.CancelHostEditor()
	a.BeginNewHost()
	close(picked)
	awaitKeyImport(t, result)
	if a.hostDraft.PrivateKey != "" || a.hostKey.err != nil || a.hostKey.importing {
		t.Fatal("previous picker result overwrote a different host draft")
	}
}

func TestHostEditorKeepsUnchangedLegacyKey(t *testing.T) {
	a := New()
	a.Hosts = []domain.Host{{ID: "legacy", Hostname: "old.example", PrivateKey: "enc:v1:opaque", Passphrase: "enc:v1:opaque-passphrase"}}
	original := a.Hosts[0]
	a.EditHost(original.ID)
	a.hostDraft.Label = "Updated label"
	if err := a.SaveHostEditor(); err != nil || !sameHostKey(a.Hosts[0], original) || a.Hosts[0].Label != "Updated label" {
		t.Fatal("editing host metadata discarded credentials from an older vault")
	}
}
