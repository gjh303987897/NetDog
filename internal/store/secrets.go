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
)

const encryptedPrefix = "enc:go:v1:"

// encryptSecret encrypts plaintext for the vault. Values already encrypted
// by this store, and legacy enc:v1 placeholders, pass through untouched.
func (s *Store) encryptSecret(plaintext string) (string, error) {
	if plaintext == "" || strings.HasPrefix(plaintext, "enc:") {
		return plaintext, nil
	}
	aead, err := s.secretAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("encrypt credential: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return encryptedPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// decryptSecret decrypts a value written by encryptSecret. Legacy
// placeholders and plaintext values are returned unchanged.
func (s *Store) decryptSecret(ciphertext string) (string, error) {
	if !strings.HasPrefix(ciphertext, encryptedPrefix) {
		return ciphertext, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, encryptedPrefix))
	if err != nil {
		return "", fmt.Errorf("decode credential: %w", err)
	}
	aead, err := s.secretAEAD()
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
	return string(plaintext), nil
}

func (s *Store) secretAEAD() (cipher.AEAD, error) {
	var key []byte
	if s.credentialKey != nil {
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
