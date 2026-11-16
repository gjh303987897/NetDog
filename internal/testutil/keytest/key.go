// Package keytest generates temporary SSH identities for tests.
package keytest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

type Key struct {
	Private, Encrypted, Public, Passphrase string
}

func New(t testing.TB) Key {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := ssh.MarshalPrivateKey(private, "test identity")
	if err != nil {
		t.Fatal(err)
	}
	passphrase := "  test 密钥 passphrase  "
	encrypted, err := ssh.MarshalPrivateKeyWithPassphrase(private, "test identity", []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return Key{
		Private: string(pem.EncodeToMemory(plain)), Encrypted: string(pem.EncodeToMemory(encrypted)),
		Public: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), Passphrase: passphrase,
	}
}
