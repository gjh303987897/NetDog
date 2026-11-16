package domain

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"netcatty/internal/testutil/keytest"
)

func TestSSHKeyFilesAndPassphrases(t *testing.T) {
	fixture := keytest.New(t)
	for _, tc := range []struct {
		name, text string
		encrypted  bool
		private    bool
	}{
		{"OpenSSH private", fixture.Private, false, true},
		{"encrypted OpenSSH", fixture.Encrypted, true, true},
		{"public with comment", fixture.Public + " deploy@example\n", false, false},
		{"BOM and CRLF", "\xef\xbb\xbf" + strings.ReplaceAll(fixture.Private, "\n", "\r\n"), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := InspectSSHKeyFile([]byte(tc.text))
			if err != nil || file.Encrypted != tc.encrypted || (file.PrivateKey != "") != tc.private {
				t.Fatal("key file was not recognized correctly")
			}
			key := SSHKey{ID: "one", Label: "Deploy", PublicKey: file.PublicKey, PrivateKey: file.PrivateKey}
			if tc.encrypted {
				if _, err := PrepareSSHKey(key); !errors.Is(err, ErrKeyPassphraseRequired) {
					t.Fatal("encrypted key did not require a passphrase")
				}
				key.Passphrase = "wrong"
				if _, err := PrepareSSHKey(key); !errors.Is(err, ErrKeyPassphraseInvalid) {
					t.Fatal("wrong passphrase was accepted")
				}
				key.Passphrase = fixture.Passphrase
			}
			prepared, err := PrepareSSHKey(key)
			if err != nil || !strings.HasPrefix(prepared.PublicKey, fixture.Public) {
				t.Fatal("could not prepare matching public metadata")
			}
			if tc.encrypted && (prepared.PrivateKey != fixture.Encrypted || prepared.Passphrase != fixture.Passphrase) {
				t.Fatal("encrypted private key or significant passphrase whitespace changed")
			}
			if prepared.ID != key.ID || prepared.Label != key.Label {
				t.Fatal("preparing key material lost identity metadata")
			}
		})
	}
	// Replacing an encrypted identity with a plaintext key clears the old passphrase.
	prepared, err := PrepareSSHKey(SSHKey{PrivateKey: fixture.Private, Passphrase: fixture.Passphrase})
	if err != nil || prepared.Passphrase != "" {
		t.Fatal("unencrypted key retained a stale passphrase")
	}
	for _, text := range []string{"", "not a key", fixture.Public + "\n" + fixture.Public, strings.Repeat("x", MaxSSHKeyFileSize+1)} {
		if _, err := InspectSSHKeyFile([]byte(text)); err == nil {
			t.Fatal("invalid, multiple or oversized keys were accepted")
		}
	}
}

func TestEncryptedPEMKeyImport(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalECPrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	block, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", raw, []byte("pem passphrase"), x509.PEMCipherAES256)
	if err != nil {
		t.Fatal(err)
	}
	data := pem.EncodeToMemory(block)
	file, err := InspectSSHKeyFile(data)
	if err != nil || !file.Encrypted {
		t.Fatal("traditional encrypted PEM was not recognized")
	}
	key, err := PrepareSSHKey(SSHKey{PrivateKey: file.PrivateKey, Passphrase: "pem passphrase"})
	if err != nil || key.PrivateKey != string(data) {
		t.Fatal("encrypted PEM was not retained")
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil || key.PublicKey != strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) {
		t.Fatal("PEM public key derivation failed")
	}
}

func TestRSAPEMKeyFiles(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := x509.EncryptPEMBlock(rand.Reader, "RSA PRIVATE KEY",
		x509.MarshalPKCS1PrivateKey(private), []byte("RSA passphrase"), x509.PEMCipherAES256)
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range []*pem.Block{
		{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)},
		{Type: "PRIVATE KEY", Bytes: pkcs8},
		encrypted,
	} {
		file, err := InspectSSHKeyFile(pem.EncodeToMemory(block))
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := PrepareSSHKey(SSHKey{PrivateKey: file.PrivateKey, Passphrase: "RSA passphrase"})
		if err != nil || !strings.HasPrefix(prepared.PublicKey, "ssh-rsa ") {
			t.Fatal("RSA PEM format did not produce a usable identity")
		}
	}
}
