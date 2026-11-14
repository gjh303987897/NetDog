//go:build linux

package store

import (
	"bytes"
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
	if len(raw) < 19 || len(raw)%aes.BlockSize != 3 {
		return "", false
	}
	version := string(raw[:3])
	body := raw[3:]
	passwords := []string{}
	switch version {
	case "v10":
		passwords = append(passwords, "peanuts")
	case "v11":
		if value := os.Getenv("NETCATTY_OSCRYPT_PASSWORD"); value != "" {
			passwords = append(passwords, value)
		}
		passwords = append(passwords, keyringPasswords()...)
	default:
		return "", false
	}
	for _, password := range passwords {
		if plaintext, ok := decryptCBC(body, password, 1); ok {
			return plaintext, true
		}
	}
	return "", false
}

func keyringPasswords() []string {
	var out []string
	for _, app := range []string{"Chrome", "Chromium", "Netcatty", "Electron"} {
		cmd := exec.Command("secret-tool", "lookup", "application", app+" Safe Storage")
		data, err := cmd.Output()
		if err != nil {
			continue
		}
		if value := strings.TrimRight(string(data), "\r\n"); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func decryptCBC(body []byte, password string, iterations int) (string, bool) {
	key, err := pbkdf2.Key(sha1.New, password, []byte("saltysalt"), iterations, 16)
	if err != nil {
		return "", false
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", false
	}
	if len(body)%aes.BlockSize != 0 {
		return "", false
	}
	out := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, legacyIV).CryptBlocks(out, body)
	unpadded, ok := unpadPKCS7(out)
	if !ok || bytes.IndexByte(unpadded, 0) == len(unpadded)-1 {
		return "", false
	}
	return string(unpadded), true
}

func unpadPKCS7(data []byte) ([]byte, bool) {
	if len(data) == 0 {
		return nil, false
	}
	padding := int(data[len(data)-1])
	if padding < 1 || padding > aes.BlockSize || padding > len(data) {
		return nil, false
	}
	for _, b := range data[len(data)-padding:] {
		if int(b) != padding {
			return nil, false
		}
	}
	return data[:len(data)-padding], true
}
