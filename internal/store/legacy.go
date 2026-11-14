package store

import (
	"encoding/base64"
	"strings"
)

const legacyPrefix = "enc:v1:"

// decryptLegacySecret decrypts an Electron safeStorage value. It reports
// false when the value is not legacy ciphertext or the platform key is
// unavailable, in which case callers keep the placeholder untouched.
func decryptLegacySecret(value string) (string, bool) {
	if !strings.HasPrefix(value, legacyPrefix) {
		return value, false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, legacyPrefix))
	if err != nil {
		return value, false
	}
	plaintext, ok := decryptLegacyBlob(raw)
	if !ok {
		return value, false
	}
	return plaintext, true
}
