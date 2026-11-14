package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestHostKeyApprovalAppendsKnownHost(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "known_hosts")
	asked := 0
	callback, err := hostKeyCallback(path, true, func(hostname, keyType, fingerprint string) bool {
		asked++
		if hostname != "example.net:22" || keyType != ssh.KeyAlgoED25519 || fingerprint == "" {
			t.Fatalf("approval = %q %q %q", hostname, keyType, fingerprint)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 22}
	if err := callback("example.net:22", remote, signer.PublicKey()); err != nil {
		t.Fatalf("approved key: %v", err)
	}
	if asked != 1 {
		t.Fatalf("asked = %d", asked)
	}
	if err := callback("example.net:22", remote, signer.PublicKey()); err != nil {
		t.Fatalf("known key: %v", err)
	}
	if asked != 1 {
		t.Fatalf("known key asked again: %d", asked)
	}
}

func TestHostKeyDeclined(t *testing.T) {
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(private)
	path := filepath.Join(t.TempDir(), "known_hosts")
	callback, err := hostKeyCallback(path, true, func(string, string, string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 22}
	if err := callback("example.net:22", remote, signer.PublicKey()); err == nil {
		t.Fatal("declined key was trusted")
	}
}
