//go:build darwin

package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"os"
	"os/exec"
	"strings"
)

var legacyIV = []byte("                ")

func decryptLegacyBlob(raw []byte) (string, bool) {
	if len(raw) < 19 || !strings.HasPrefix(string(raw), "v10") || len(raw)%aes.BlockSize != 3 {
		return "", false
	}
	passwords := []string{}
	if value := os.Getenv("NETCATTY_OSCRYPT_PASSWORD"); value != "" {
		passwords = append(passwords, value)
	}
	for _, service := range []string{"Chrome Safe Storage", "Chromium Safe Storage", "Netcatty Safe Storage"} {
		cmd := exec.Command("security", "find-generic-password", "-w", "-s", service)
		if data, err := cmd.Output(); err == nil {
			if value := strings.TrimRight(string(data), "\r\n"); value != "" {
				passwords = append(passwords, value)
			}
		}
	}
	for _, password := range passwords {
		if plaintext, ok := decryptMacCBC(raw[3:], password); ok {
			return plaintext, true
		}
	}
	return "", false
}

func decryptMacCBC(body []byte, password string) (string, bool) {
	key, err := pbkdf2.Key(sha1.New, password, []byte("saltysalt"), 1003, 16)
	if err != nil {
		return "", false
	}
	block, err := aes.NewCipher(key)
	if err != nil || len(body)%aes.BlockSize != 0 {
		return "", false
	}
	out := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, legacyIV).CryptBlocks(out, body)
	if len(out) == 0 {
		return "", false
	}
	padding := int(out[len(out)-1])
	if padding < 1 || padding > aes.BlockSize || padding > len(out) {
		return "", false
	}
	return string(out[:len(out)-padding]), true
}
