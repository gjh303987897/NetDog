package domain

import (
	"fmt"
	"strings"
)

// SSHKey stores public metadata and optional private material.
type SSHKey struct {
	ID             string         `json:"id"`
	Label          string         `json:"label"`
	PublicKey      string         `json:"publicKey,omitempty"`
	PrivateKey     string         `json:"privateKey,omitempty"`
	Passphrase     string         `json:"passphrase,omitempty"`
	Encryption     KeyEncryption  `json:"keyEncryption,omitempty"`
	PassphraseMode PassphraseMode `json:"passphraseMode,omitempty"`
}

// Snippet is a reusable command.
type Snippet struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Command string   `json:"command"`
	Tags    []string `json:"tags,omitempty"`
}

// KnownHost records a trusted host key fingerprint.
type KnownHost struct {
	ID          string `json:"id"`
	Hostname    string `json:"hostname"`
	Port        int    `json:"port,omitempty"`
	KeyType     string `json:"keyType,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// PortForward describes a saved local port forward.
type PortForward struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	HostID     string `json:"hostId"`
	LocalPort  int    `json:"localPort"`
	RemoteHost string `json:"remoteHost"`
	RemotePort int    `json:"remotePort"`
}

func (k SSHKey) DisplayName() string {
	if k.Label != "" {
		return k.Label
	}
	return "Untitled key"
}

func (s Snippet) DisplayName() string {
	if s.Label != "" {
		return s.Label
	}
	return s.Command
}

func (k KnownHost) Address() string {
	return fmt.Sprintf("%s:%d", k.Hostname, k.Port)
}

func (p PortForward) Address() string {
	return fmt.Sprintf("127.0.0.1:%d -> %s:%d", p.LocalPort, strings.TrimSpace(p.RemoteHost), p.RemotePort)
}

// Matches reports whether any display text matches a query.
func (k SSHKey) Matches(query string) bool {
	return matchesQuery(query, k.Label, k.PublicKey)
}

func (s Snippet) Matches(query string) bool {
	return matchesQuery(query, s.Label, s.Command)
}

func (k KnownHost) Matches(query string) bool {
	return matchesQuery(query, k.Hostname, k.Fingerprint)
}

func (p PortForward) Matches(query string) bool {
	return matchesQuery(query, p.Label, p.RemoteHost, fmt.Sprint(p.LocalPort))
}

func matchesQuery(query string, values ...string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), query) {
			return true
		}
	}
	return false
}
