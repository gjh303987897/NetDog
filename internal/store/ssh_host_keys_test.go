package store

import (
	"crypto/ed25519"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func hostKeyFixture(t *testing.T) ssh.PublicKey {
	t.Helper()
	public, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestSSHHostKeysRemoveExactRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	if records, err := ListSSHHostKeys(path); err != nil || len(records) != 0 {
		t.Fatalf("missing file = %v, %v", records, err)
	}
	key, replacement := hostKeyFixture(t), hostKeyFixture(t)
	alias := knownhosts.Line([]string{"server.test:2222", "alias.test:2222"}, key) + " changed comment\r\n"
	hash := knownhosts.HashHostname("private.test") + " " + string(ssh.MarshalAuthorizedKey(replacement))
	protected := "# profile comment\r\n@cert-authority " + knownhosts.Line([]string{"*.test"}, replacement) + "\n" +
		"@revoked " + knownhosts.Line([]string{"old.test"}, hostKeyFixture(t)) + "\n" + hash
	if err := os.WriteFile(path, []byte(alias+protected+alias), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := ListSSHHostKeys(path)
	if err != nil || len(entries) != 2 || len(entries[0].Hosts) != 2 || entries[0].Fingerprint != ssh.FingerprintSHA256(key) || entries[1].Fingerprint != ssh.FingerprintSHA256(replacement) {
		t.Fatalf("entries = %+v, %v", entries, err)
	}
	if err := ForgetSSHHostKey(path, entries[0].ID); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != protected {
		t.Fatalf("unrelated records changed: %q, %v", data, err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 2222}
	callback, err := knownhosts.New(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"server.test:2222", "alias.test:2222"} {
		var keyErr *knownhosts.KeyError
		if err := callback(address, remote, key); !errors.As(err, &keyErr) || len(keyErr.Want) != 0 {
			t.Fatalf("forgotten key for %s did not become unknown: %v", address, err)
		}
	}
	if err := RecordSSHHostKey(t.Context(), path, "server.test:2222", remote, replacement); err != nil {
		t.Fatal(err)
	}
	if err := ForgetSSHHostKey(path, entries[0].ID); !errors.Is(err, ErrSSHHostKeyMissing) {
		t.Fatalf("stale removal = %v", err)
	}
	if err := RecordSSHHostKey(t.Context(), path, "server.test:2222", remote, key); err == nil {
		t.Fatal("a changed key replaced an existing trust record")
	}
	callback, err = knownhosts.New(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := callback("server.test:2222", remote, replacement); err != nil {
		t.Fatalf("replacement key rejected: %v", err)
	}
}
