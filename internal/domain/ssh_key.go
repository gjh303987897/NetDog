package domain

import (
	"bytes"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

const MaxSSHKeyFileSize = 1 << 20

var (
	ErrInvalidSSHKey         = errors.New("Choose a valid OpenSSH or PEM private key, or an OpenSSH public key.")
	ErrInvalidSSHPrivateKey  = errors.New("Choose a valid OpenSSH or PEM private key.")
	ErrKeyPassphraseRequired = errors.New("This private key is encrypted. Enter its passphrase before saving.")
	ErrKeyPassphraseInvalid  = errors.New("Could not decrypt the private key. Check its passphrase and file format.")
)

// SSHKeyFile contains imported material without decrypting or rewriting an
// encrypted private key. Public metadata is derived again after unlocking.
type SSHKeyFile struct {
	PublicKey  string
	PrivateKey string
	Encrypted  bool
}

func authorizedKey(data []byte) (string, error) {
	key, comment, _, rest, err := ssh.ParseAuthorizedKey(data)
	if err != nil || len(bytes.TrimSpace(rest)) != 0 {
		return "", ErrInvalidSSHKey
	}
	text := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	if comment != "" {
		text += " " + comment
	}
	return text, nil
}

// InspectSSHKeyFile accepts one public key or one supported private key.
// An encrypted key is a valid import even before its passphrase is available.
func InspectSSHKeyFile(data []byte) (SSHKeyFile, error) {
	if len(data) > MaxSSHKeyFileSize {
		return SSHKeyFile{}, ErrInvalidSSHKey
	}
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if public, err := authorizedKey(data); err == nil {
		return SSHKeyFile{PublicKey: public}, nil
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		return SSHKeyFile{
			PrivateKey: string(data) + "\n",
			PublicKey:  strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))),
		}, nil
	}
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		// Do not trust the embedded public part until the private key has
		// actually been decrypted and verified at save time.
		return SSHKeyFile{PrivateKey: string(data) + "\n", Encrypted: true}, nil
	}
	return SSHKeyFile{}, ErrInvalidSSHKey
}

// ParseSSHPrivateKey unlocks an SSH private key and reports whether it is encrypted.
// An empty passphrase can be used to detect encryption without trying to unlock the key.
func ParseSSHPrivateKey(privateKey, passphrase string) (ssh.Signer, bool, error) {
	data := []byte(privateKey)
	signer, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		return signer, false, err
	}
	if passphrase == "" {
		return nil, true, ErrKeyPassphraseRequired
	}
	signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
	if err != nil {
		return nil, true, ErrKeyPassphraseInvalid
	}
	return signer, true, nil
}

// PrepareSSHKey verifies credentials and derives the matching public key.
// The returned private material remains in its original encrypted format.
func PrepareSSHKey(key SSHKey) (SSHKey, error) {
	if strings.TrimSpace(key.PrivateKey) == "" {
		if strings.TrimSpace(key.PublicKey) != "" {
			public, err := authorizedKey([]byte(key.PublicKey))
			if err != nil {
				return key, err
			}
			key.PublicKey = public
		}
		key.Passphrase = ""
		return key, nil
	}
	signer, encrypted, err := ParseSSHPrivateKey(key.PrivateKey, key.Passphrase)
	if err != nil {
		if !encrypted {
			err = ErrInvalidSSHKey
		}
		return key, err
	}
	if !encrypted {
		key.Passphrase = ""
	}
	key.PublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	return key, nil
}
