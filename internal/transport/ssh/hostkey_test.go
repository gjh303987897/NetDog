package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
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
	callback, err := hostKeyCallback(t.Context(), path, true, func(_ context.Context, key HostKeyChallenge) error {
		asked++
		if key.Address != "example.net:22" || key.KeyType != ssh.KeyAlgoED25519 || key.Fingerprint == "" {
			t.Fatalf("approval = %+v", key)
		}
		return nil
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
	callback, err := hostKeyCallback(t.Context(), path, true, func(context.Context, HostKeyChallenge) error { return ErrHostKeyRejected })
	if err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 22}
	if err := callback("example.net:22", remote, signer.PublicKey()); !errors.Is(err, ErrHostKeyRejected) {
		t.Fatalf("expected rejected host key, got %v", err)
	}
}
