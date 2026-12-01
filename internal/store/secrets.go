package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/user"
	"strings"

	"netdog/internal/brand"
	"netdog/internal/domain"
)

const (
	encryptedPrefix       = "enc:go:v1:"
	systemEncryptedPrefix = "enc:go:v2:"
)

func nativeCiphertext(value string) bool {
	return strings.HasPrefix(value, encryptedPrefix) || strings.HasPrefix(value, systemEncryptedPrefix)
}

func (s *Store) SealSSHSecret(value string) (string, error) { return s.encryptSecret(value) }

func (s *Store) OpenSSHSecret(value string) (string, error) {
	_, err := s.decryptField(&value)
	return value, err
}

// encryptSecret encrypts plaintext for the vault. Values already encrypted
// by this store, and legacy enc:v1 placeholders, pass through untouched.
func (s *Store) encryptSecret(plaintext string) (string, error) {
	if nativeCiphertext(plaintext) || strings.HasPrefix(plaintext, legacyPrefix) {
		return plaintext, nil
	}
	return s.encryptPlaintext(plaintext)
}

func (s *Store) encryptPlaintext(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	aead, err := s.secretAEAD(s.writePrefix())
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("encrypt credential: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return s.writePrefix() + base64.StdEncoding.EncodeToString(sealed), nil
}

// decryptSecret decrypts a value written by encryptSecret. Legacy
// placeholders and plaintext values are returned unchanged.
func (s *Store) decryptSecret(ciphertext string) (string, error) {
	prefix := encryptedPrefix
	if strings.HasPrefix(ciphertext, systemEncryptedPrefix) {
		prefix = systemEncryptedPrefix
	}
	if !strings.HasPrefix(ciphertext, prefix) {
		return ciphertext, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, prefix))
	if err != nil {
		return "", fmt.Errorf("decode credential: %w", err)
	}
	aead, err := s.secretAEAD(prefix)
	if err != nil {
		return "", err
	}
	if len(raw) < aead.NonceSize() {
		return "", fmt.Errorf("decode credential: value is too short")
	}
	nonce, payload := raw[:aead.NonceSize()], raw[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt credential: %w", err)
	}
	defer clear(plaintext)
	return string(plaintext), nil
}

func (s *Store) writePrefix() string {
	if s.systemKey {
		return systemEncryptedPrefix
	}
	return encryptedPrefix
}

func (s *Store) secretAEAD(prefix string) (cipher.AEAD, error) {
	var key []byte
	if prefix == systemEncryptedPrefix && !s.systemKey {
		return nil, fmt.Errorf("system credential key is required")
	}
	if s.credentialKey != nil && (!s.systemKey || prefix == systemEncryptedPrefix) {
		key = s.credentialKey[:]
	} else {
		key = secretKey()
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func secretKey() []byte {
	material := brand.Env("SECRET")
	if material == "" {
		hostname, _ := os.Hostname()
		username := ""
		if current, err := user.Current(); err == nil {
			username = current.Username
		}
		machineID := ""
		if data, err := os.ReadFile("/etc/machine-id"); err == nil {
			machineID = strings.TrimSpace(string(data))
		}
		// This is part of the enc:go:v1 key derivation used by existing vaults.
		material = "netcatty-native:" + hostname + ":" + username + ":" + machineID
	}
	sum := sha256.Sum256([]byte(material))
	return sum[:]
}

// Populate metadata for old records once. For current records the app only
// decrypts SSH material when the transport asks for a signer.
func (s *Store) loadSSHFields(privateKey, passphrase *string, encrypted *domain.KeyEncryption, publicKey *string, sealed bool) (bool, error) {
	if sealed && *encrypted != "" && (*privateKey == "" || nativeCiphertext(*privateKey) || strings.HasPrefix(*privateKey, "enc:v1:")) &&
		(*passphrase == "" || nativeCiphertext(*passphrase) || strings.HasPrefix(*passphrase, "enc:v1:")) {
		return false, nil
	}
	private, pass := *privateKey, *passphrase
	legacyPrivate, err := s.decryptField(&private)
	if err != nil {
		return false, err
	}
	legacyPass, err := s.decryptField(&pass)
	if err != nil {
		return false, err
	}
	changed := legacyPrivate || legacyPass
	if sealed && *encrypted == "" && private != "" {
		signer, locked, err := domain.ParseSSHPrivateKey(private, "")
		if err != nil && locked && pass != "" {
			signer, _, _ = domain.ParseSSHPrivateKey(private, pass)
		}
		if signer != nil && publicKey != nil {
			*publicKey = domain.SSHPublicKey(signer)
		}
		if signer != nil || locked {
			*encrypted = domain.PrivateKeyEncryption(locked)
			changed = true
		}
	}
	if sealed {
		beforeKey, beforePass := *privateKey, *passphrase
		if !nativeCiphertext(*privateKey) || legacyPrivate {
			*privateKey, err = s.encryptSecret(private)
		}
		if err == nil && (!nativeCiphertext(*passphrase) || legacyPass) {
			*passphrase, err = s.encryptSecret(pass)
		}
		return changed || beforeKey != *privateKey || beforePass != *passphrase, err
	}
	*privateKey, *passphrase = private, pass
	return changed, nil
}
