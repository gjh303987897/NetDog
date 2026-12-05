package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// SSHHostKey describes one trusted entry in NetDog's known_hosts file.
// The ID identifies the complete record so a stale confirmation cannot
// remove a replacement key for the same host.
type SSHHostKey struct {
	ID          [sha256.Size]byte
	Hosts       []string
	KeyType     string
	Fingerprint string
}

var (
	sshHostKeysMu        sync.Mutex
	ErrSSHHostKeyMissing = errors.New("This SSH host fingerprint is no longer saved.")
)

func sshHostKeyAt(line []byte) (SSHHostKey, bool) {
	marker, hosts, key, _, _, err := ssh.ParseKnownHosts(line)
	if err != nil || marker != "" {
		return SSHHostKey{}, false
	}
	return SSHHostKey{ID: sha256.Sum256(bytes.TrimRight(line, "\r\n")), Hosts: hosts,
		KeyType: key.Type(), Fingerprint: ssh.FingerprintSHA256(key)}, true
}

func ListSSHHostKeys(path string) ([]SSHHostKey, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []SSHHostKey
	seen := make(map[[sha256.Size]byte]bool)
	for line := range bytes.Lines(data) {
		if record, ok := sshHostKeyAt(line); ok && !seen[record.ID] {
			records = append(records, record)
			seen[record.ID] = true
		}
	}
	return records, nil
}

func ForgetSSHHostKey(path string, id [sha256.Size]byte) error {
	sshHostKeysMu.Lock()
	defer sshHostKeysMu.Unlock()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrSSHHostKeyMissing
	}
	if err != nil {
		return err
	}
	var kept []byte
	found := false
	for line := range bytes.Lines(data) {
		if sha256.Sum256(bytes.TrimRight(line, "\r\n")) == id {
			if _, ok := sshHostKeyAt(line); ok {
				found = true
				continue
			}
		}
		kept = append(kept, line...)
	}
	if !found {
		return ErrSSHHostKeyMissing
	}
	return replacePrivateFile(path, kept)
}

// RecordSSHHostKey saves an explicitly approved key only if the address is
// still unknown. Recheck under the same lock used for removals and approvals.
func RecordSSHHostKey(ctx context.Context, path, address string, remote net.Addr, key ssh.PublicKey) error {
	if address == "" || strings.ContainsAny(address, "\x00\r\n\t ,*?!#@|") {
		return errors.New("invalid SSH host key address")
	}
	sshHostKeysMu.Lock()
	defer sshHostKeysMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	callback, err := knownhosts.New(path)
	if err != nil {
		return fmt.Errorf("known hosts: %w", err)
	}
	if err := callback(address, remote, key); err == nil {
		return nil
	} else {
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) || len(keyErr.Want) > 0 {
			return err
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	data = append(data, knownhosts.Line([]string{address}, key)...)
	data = append(data, '\n')
	if err := replacePrivateFile(path, data); err != nil {
		return fmt.Errorf("known hosts: %w", err)
	}
	return nil
}
