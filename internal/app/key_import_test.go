package app

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/keytest"
	sshtransport "netdog/internal/transport/ssh"
)

func awaitKeyImport(t *testing.T, done <-chan struct{}) {
	t.Helper()
	if done == nil {
		t.Fatal("key import did not start")
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("key import did not finish")
	}
}

func TestKeyFileImportEncryptedEditorAndAuthentication(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	fixture := keytest.New(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(file, []byte(fixture.Encrypted), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(a.CloseAll)
	if err := a.AttachStore(s); err != nil {
		t.Fatal(err)
	}
	a.Section = SectionKeychain
	a.BeginNewKey()
	awaitKeyImport(t, a.chooseKeyFileWith(func() ([]string, error) { return []string{file}, nil }))
	if a.keyDraft.Label != "id_ed25519" || !a.keyEncrypted || a.keyDraft.PrivateKey != fixture.Encrypted {
		t.Fatal("selected encrypted file did not populate the editor")
	}
	tt := ui.NewTester(a.View, 1000, 820)
	if _, ok := tt.Find("Import key file"); !ok {
		t.Fatal("file import button missing")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if !a.keyEditor || len(a.Keys) != 0 || a.keyErr != domain.ErrKeyPassphraseRequired.Error() {
		t.Fatal("encrypted key was saved without its passphrase")
	}
	passphrase, ok := tt.AccessByRole(ui.RoleTextField, "Key passphrase")
	if !ok || !passphrase.Password {
		t.Fatal("masked passphrase input missing")
	}
	tt.ClickAt(passphrase.Bounds.X+passphrase.Bounds.W/2, passphrase.Bounds.Y+passphrase.Bounds.H/2)
	tt.Type("wrong")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if !a.keyEditor || len(a.Keys) != 0 || a.keyErr != domain.ErrKeyPassphraseInvalid.Error() {
		t.Fatalf("wrong passphrase result: editor=%v identities=%d passphrase length=%d error=%q",
			a.keyEditor, len(a.Keys), len(a.keyDraft.Passphrase), a.keyErr)
	}
	a.keyDraft.Passphrase = fixture.Passphrase
	a.keyDraft.PassphraseMode = domain.PassphraseRemember
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if a.keyEditor || len(a.Keys) != 1 || a.Keys[0].PublicKey != fixture.Public ||
		a.Keys[0].PrivateKey == fixture.Encrypted || a.Keys[0].Passphrase == fixture.Passphrase || a.Keys[0].PassphraseMode != domain.PassphraseRemember {
		t.Fatal("valid encrypted identity did not save correctly")
	}
	reloaded := New()
	t.Cleanup(reloaded.CloseAll)
	if err := reloaded.AttachStore(s); err != nil || len(reloaded.Keys) != 1 || reloaded.Keys[0] != a.Keys[0] {
		t.Fatal("encrypted imported identity did not survive relaunch")
	}
	// Authenticate a real loopback SSH connection using the saved keychain
	// identity, with no password or SSH-agent fallback.
	signer, err := ssh.ParsePrivateKey([]byte(fixture.Private))
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, public ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(public.Marshal(), signer.PublicKey().Marshal()) {
			return nil, fmt.Errorf("unexpected public key")
		}
		return nil, nil
	}}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	accepted := make(chan error, 1)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			accepted <- err
			return
		}
		defer raw.Close()
		_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
		conn, _, _, err := ssh.NewServerConn(raw, config)
		accepted <- err
		if conn != nil {
			_ = conn.Close()
		}
	}()
	host := domain.NormalizeHost(domain.Host{ID: "server", Hostname: "127.0.0.1",
		Port: listener.Addr().(*net.TCPAddr).Port, Username: "deploy", IdentityFileID: reloaded.Keys[0].ID})
	route, err := reloaded.sshRoute(host)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := sshtransport.DialClientRouteWithApproval(ctx, route, filepath.Join(dir, "known_hosts"), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	if err := <-accepted; err != nil {
		t.Fatal(err)
	}
}

func TestKeyImportCancellationAndDraftProtection(t *testing.T) {
	a := New()
	t.Cleanup(a.CloseAll)
	a.BeginNewKey()
	original := a.keyDraft
	awaitKeyImport(t, a.chooseKeyFileWith(func() ([]string, error) { return nil, nil }))
	if a.keyDraft != original || a.keyErr != "" || a.keyImporting {
		t.Fatal("canceling the file picker changed the editor")
	}
	awaitKeyImport(t, a.chooseKeyFileWith(func() ([]string, error) {
		return []string{filepath.Join(t.TempDir(), "missing")}, nil
	}))
	if a.keyDraft != original || a.keyErr == "" {
		t.Fatal("failed import overwrote the current draft")
	}
	// Closing and reopening an editor invalidates an outstanding picker.
	gate := make(chan struct{})
	done := a.chooseKeyFileWith(func() ([]string, error) { <-gate; return nil, fmt.Errorf("stale picker error") })
	a.CancelKeyEditor()
	a.BeginNewKey()
	a.keyDraft.Label = "Next identity"
	close(gate)
	awaitKeyImport(t, done)
	if a.keyDraft.Label != "Next identity" || a.keyErr != "" || a.keyImporting {
		t.Fatal("stale picker result changed the new editor")
	}
	// A user may continue editing while the native picker is open.
	fixture := keytest.New(t)
	file := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(file, []byte(fixture.Private), 0o600); err != nil {
		t.Fatal(err)
	}
	gate = make(chan struct{})
	done = a.chooseKeyFileWith(func() ([]string, error) { <-gate; return []string{file}, nil })
	a.keyDraft.Label = "User edit"
	close(gate)
	awaitKeyImport(t, done)
	if a.keyDraft.Label != "User edit" || a.keyDraft.PrivateKey != "" {
		t.Fatal("file picker overwrote edits made after it opened")
	}
	a.keyDraft.PrivateKey, a.keyDraft.Passphrase = fixture.Encrypted, fixture.Passphrase
	awaitKeyImport(t, a.chooseKeyFileWith(func() ([]string, error) { return []string{file}, nil }))
	if a.keyDraft.Label != "User edit" || a.keyDraft.Passphrase != "" || a.keyEncrypted {
		t.Fatal("plain key replacement retained stale passphrase or replaced the user label")
	}
	if err := os.WriteFile(file, []byte(fixture.Public+" deploy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitKeyImport(t, a.chooseKeyFileWith(func() ([]string, error) { return []string{file}, nil }))
	if a.keyDraft.PrivateKey != "" || a.keyDraft.PublicKey != fixture.Public+" deploy" || a.keyDraft.Passphrase != "" {
		t.Fatal("public key import retained old private credentials")
	}
}

func TestKeyEditorPreservesLegacyAndFailedSave(t *testing.T) {
	a := New()
	t.Cleanup(a.CloseAll)
	a.Keys = []domain.SSHKey{{ID: "legacy", Label: "Old label", PrivateKey: "enc:v1:opaque", Passphrase: "enc:v1:opaque-pass"}}
	a.EditKey("legacy")
	a.keyDraft.Label = "New label"
	if err := a.SaveKeyEditor(); err != nil || a.Keys[0].PrivateKey != "enc:v1:opaque" {
		t.Fatal("label edit discarded legacy ciphertext")
	}
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.store = s
	a.BeginNewKey()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveKeyEditor(); err == nil || !a.keyEditor || len(a.Keys) != 1 {
		t.Fatal("failed persistence closed the editor or added an unsaved identity")
	}
}

func TestWriteEncryptedKeyEditorSnapshot(t *testing.T) {
	a := New()
	t.Cleanup(a.CloseAll)
	a.Settings.Language = domain.LanguageChinese
	a.ApplyLanguage()
	a.Section = SectionKeychain
	a.BeginNewKey()
	a.keyDraft.Label = "部署密钥"
	a.keyFileName, a.keyEncrypted = "id_ed25519", true
	a.keyDraft.PrivateKey = "-----BEGIN OPENSSH PRIVATE KEY-----\n…\n-----END OPENSSH PRIVATE KEY-----"
	tt := ui.NewTester(a.View, 860, 680)
	if _, ok := tt.Find("从文件导入密钥"); !ok {
		t.Fatal("translated import control missing")
	}
	if _, ok := tt.Find("密钥口令"); !ok {
		t.Fatal("passphrase field missing")
	}
	f, err := os.Create(filepath.Join("testdata", "key-editor-encrypted-zh.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
