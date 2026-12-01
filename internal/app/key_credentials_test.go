package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/keytest"
	"netdog/internal/testutil/sshtest"
)

func TestKeyPassphrasePolicyAndHiddenEditor(t *testing.T) {
	fixture := keytest.New(t)
	vault, err := store.OpenWithKey(t.TempDir(), [32]byte{1})
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(a.CloseAll)
	if err := a.AttachStore(vault); err != nil {
		t.Fatal(err)
	}
	a.Section = SectionKeychain
	a.BeginNewKey()
	a.keyDraft.PrivateKey, a.keyDraft.Passphrase = fixture.Encrypted, fixture.Passphrase
	a.keyDraft.PassphraseMode = domain.PassphraseThisRun
	if err := a.SaveKeyEditor(); err != nil {
		t.Fatal(err)
	}
	id := a.Keys[0].ID
	host := domain.Host{Hostname: "server", IdentityFileID: id}
	route, err := a.sshRoute(host)
	if err != nil {
		t.Fatal(err)
	}
	if signer, err := route[0].SSHSigner(t.Context(), false); err != nil || domain.SSHPublicKey(signer) != fixture.Public {
		t.Fatalf("run cache failed: %v", err)
	}
	loaded := New()
	t.Cleanup(loaded.CloseAll)
	if err := loaded.AttachStore(vault); err != nil {
		t.Fatal(err)
	}
	if loaded.Keys[0].Passphrase != "" || loaded.Keys[0].PassphraseMode != domain.PassphraseThisRun {
		t.Fatal("the run passphrase was persisted")
	}
	routeAfterRestart, err := loaded.sshRoute(host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := routeAfterRestart[0].SSHSigner(t.Context(), false); !errors.Is(err, errSSHUnlockRequired) {
		t.Fatalf("want unlock after relaunch: %v", err)
	}

	a.EditKey(id)
	tt := ui.NewTester(a.View, 1000, 850)
	if a.keyDraft.PrivateKey != "" || a.keyDraft.Passphrase != "" {
		t.Fatal("editing restored secret material")
	}
	if _, ok := tt.Find("Private key"); ok {
		t.Fatal("an existing key exposed a private key field")
	}
	_, fingerprint := a.Keys[0].PublicKeyDetails()
	if !tt.HasText("ssh-ed25519 · "+fingerprint) || !tt.HasText("Passphrase remembered for this run") {
		t.Fatal("missing public metadata or passphrase status")
	}
	if err := tt.Click("Copy public key"); err != nil || tt.Clipboard() != fixture.Public {
		t.Fatalf("copy public key: %v", err)
	}
	a.keyDraft.Label = "Renamed"
	a.keyDraft.PassphraseMode = domain.PassphraseAlwaysAsk
	if err := a.SaveKeyEditor(); err != nil {
		t.Fatal(err)
	}
	if _, err := route[0].SSHSigner(t.Context(), false); !errors.Is(err, errSSHUnlockRequired) || len(a.runKeyPassphrases) != 0 {
		t.Fatalf("an existing route retained the previous passphrase policy: %v", err)
	}

	a.EditKey(id)
	a.keyDraft.PassphraseMode = domain.PassphraseRemember
	a.keyDraft.Passphrase = fixture.Passphrase
	if err := a.SaveKeyEditor(); err != nil {
		t.Fatal(err)
	}
	persisted, _, err := vault.Load()
	if err != nil || persisted.Keys[0].Passphrase != fixture.Passphrase {
		t.Fatalf("could not recover the explicitly saved passphrase: %v", err)
	}
	a.DeleteKey(id)
	if _, err := route[0].SSHSigner(t.Context(), false); !errors.Is(err, errSSHKeyUnavailable) {
		t.Fatalf("removed identity could be used: %v", err)
	}
}

func TestSSHReconnectWaitsForKeyAndResumesSameTerminal(t *testing.T) {
	fixture := keytest.New(t)
	server := sshtest.Start(t, "unlock", nil)
	a := New()
	t.Cleanup(a.CloseAll)
	a.MobileWindowOptions("android")
	a.Settings.VerifyHostKeys = false
	a.Settings.SSHAutoReconnect = true
	a.Keys = []domain.SSHKey{{ID: "unlock", Label: "Deploy key", PrivateKey: fixture.Encrypted,
		Passphrase: fixture.Passphrase, PassphraseMode: domain.PassphraseRemember, Encryption: domain.KeyEncrypted}}
	host := server.Host
	host.IdentityFileID = "unlock"
	a.Hosts = []domain.Host{host}
	a.OpenHost(host)
	id := a.Active
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil })
	a.stateMu.Lock()
	terminal := a.mobile.terminals[id]
	a.Keys[0].PassphraseMode, a.Keys[0].Passphrase = domain.PassphraseAlwaysAsk, ""
	a.stateMu.Unlock()
	server.Disconnect()
	waitSSHState(t, a, func() bool {
		s := a.sshSessions[id]
		return s.waitingForKey && s.dial == nil && len(a.keyUnlockQueue) == 0
	})
	tt := ui.NewTester(a.View, 500, 860)
	if err := tt.Click("Unlock and reconnect"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool { return len(a.keyUnlockQueue) == 1 })
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool { return a.sshSessions[id].waitingForKey && len(a.keyUnlockQueue) == 0 })
	tt.Frame()
	if err := tt.Click("Unlock and reconnect"); err != nil {
		t.Fatal(err)
	}
	waitSSHState(t, a, func() bool { return len(a.keyUnlockQueue) == 1 })
	submit := func(passphrase string) {
		t.Helper()
		tt.Frame()
		field, ok := tt.AccessByRole(ui.RoleTextField, "Key passphrase")
		if !ok || !field.Password {
			t.Fatal("unlock input is missing or unmasked")
		}
		tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
		tt.Type(passphrase)
		if err := tt.Click("Unlock"); err != nil {
			t.Fatal(err)
		}
	}
	submit("wrong")
	waitSSHState(t, a, func() bool { return len(a.keyUnlockQueue) == 1 && a.keyUnlockQueue[0].status != "" })
	submit(fixture.Passphrase)
	waitSSHState(t, a, func() bool { return a.sessionConns[id] != nil && len(a.keyUnlockQueue) == 0 })
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if a.mobile.terminals[id] != terminal || len(a.runKeyPassphrases) != 0 {
		t.Fatal("unlock changed the terminal or retained an ask-every-time passphrase")
	}
}

func TestSSHUnlockClosesOnContextCancellation(t *testing.T) {
	fixture := keytest.New(t)
	a := New()
	t.Cleanup(a.CloseAll)
	a.Keys = []domain.SSHKey{{ID: "unlock", PrivateKey: fixture.Encrypted}}
	host := a.authorizeSSHHost(domain.Host{Hostname: "test", IdentityFileID: "unlock"}, false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := host.SSHSigner(ctx, true); result <- err }()
	waitSSHState(t, a, func() bool { return len(a.keyUnlockQueue) == 1 })
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("authentication remained blocked after cancellation")
	}
	waitSSHState(t, a, func() bool { return len(a.keyUnlockQueue) == 0 })
}
