//go:build linux

package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"netcatty/internal/domain"
)

func legacyBlob(t *testing.T, prefix, password, plaintext string) string {
	t.Helper()
	key, err := pbkdf2.Key(sha1.New, password, []byte("saltysalt"), 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	padding := aes.BlockSize - len(plaintext)%aes.BlockSize
	data := append([]byte(plaintext), make([]byte, padding)...)
	for i := len(data) - padding; i < len(data); i++ {
		data[i] = byte(padding)
	}
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, legacyIV).CryptBlocks(out, data)
	return legacyPrefix + base64.StdEncoding.EncodeToString(append([]byte(prefix), out...))
}

func TestLegacyV10Migration(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	legacy := legacyBlob(t, "v10", "peanuts", "hunter2")
	if err := s.Save(State{Hosts: []domain.Host{{ID: "one", Hostname: "one.example.net", Password: legacy}}}); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Hosts[0].Password != "hunter2" {
		t.Fatalf("password = %q", got.Hosts[0].Password)
	}
	raw, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), legacyPrefix+"v10") || strings.Contains(string(raw), legacy) {
		t.Fatal("legacy ciphertext was not rewritten")
	}
}

func TestLegacyV11UsesKeyOverride(t *testing.T) {
	t.Setenv("NETCATTY_OSCRYPT_PASSWORD", "keyring-secret")
	legacy := legacyBlob(t, "v11", "keyring-secret", "secret")
	if plaintext, ok := decryptLegacySecret(legacy); !ok || plaintext != "secret" {
		t.Fatalf("plaintext=%q ok=%v", plaintext, ok)
	}
}
