package domain

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Protocol is the transport a saved host opens by default.
type Protocol string

const (
	ProtocolSSH    Protocol = "ssh"
	ProtocolLocal  Protocol = "local"
	ProtocolTelnet Protocol = "telnet"
	ProtocolSerial Protocol = "serial"
	ProtocolMosh   Protocol = "mosh"
	ProtocolET     Protocol = "et"
	ProtocolVNC    Protocol = "vnc"
	ProtocolRDP    Protocol = "rdp"
)

// Host is a saved connection. The store encrypts its credentials at rest.
type Host struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Hostname       string   `json:"hostname"`
	Username       string   `json:"username"`
	Port           int      `json:"port,omitempty"`
	Group          string   `json:"group,omitempty"`
	Protocol       Protocol `json:"protocol,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	OS             string   `json:"os,omitempty"`
	OSOverride     HostOS   `json:"osOverride,omitempty"`
	DetectedOS     HostOS   `json:"detectedOs,omitempty"`
	DeviceType     string   `json:"deviceType,omitempty"`
	AuthMethod     string   `json:"authMethod,omitempty"`
	IdentityFileID string   `json:"identityFileId,omitempty"`
	ProxyProfileID string   `json:"proxyProfileId,omitempty"`
	JumpHostID     string   `json:"jumpHostId,omitempty"`
	// Retain the previous per-host preference when reading or exporting a vault.
	SSHUseTmux bool `json:"sshUseTmux,omitempty"`
	// Password may be an undecryptable enc:v1 placeholder imported from an
	// older vault. Preserve it until legacy credential migration succeeds.
	Password       string         `json:"password,omitempty"`
	PrivateKey     string         `json:"privateKey,omitempty"`
	Passphrase     string         `json:"passphrase,omitempty"`
	KeyEncryption  KeyEncryption  `json:"keyEncryption,omitempty"`
	PassphraseMode PassphraseMode `json:"passphraseMode,omitempty"`
	// SSHSigner is a runtime-only resolver. Route snapshots need no private key text.
	SSHSigner func(context.Context, bool) (ssh.Signer, error) `json:"-"`
	BaudRate  int                                             `json:"baudRate,omitempty"`
	DataBits  int                                             `json:"dataBits,omitempty"`
	StopBits  int                                             `json:"stopBits,omitempty"`
	Parity    string                                          `json:"parity,omitempty"`
	ETPort    int                                             `json:"etPort,omitempty"`

	TerminalLogRules string `json:"terminalLogRules,omitempty"`
	RDPDomain        string `json:"rdpDomain,omitempty"`
	RDPCertificate   string `json:"rdpCertificate,omitempty"`
}

// NormalizeHost applies connection defaults to saved and imported hosts.
func NormalizeHost(host Host) Host {
	host.ID = strings.TrimSpace(host.ID)
	host.Label = strings.TrimSpace(host.Label)
	host.Hostname = strings.TrimSpace(host.Hostname)
	host.Username = strings.TrimSpace(host.Username)
	host.Group = strings.TrimSpace(host.Group)
	host.JumpHostID = strings.TrimSpace(host.JumpHostID)
	host.TerminalLogRules = strings.TrimSpace(host.TerminalLogRules)

	if host.Protocol == "" {
		host.Protocol = ProtocolSSH
	}
	if host.Protocol == ProtocolSSH && host.Port == 0 {
		host.Port = 22
	}
	if host.Protocol.IsRemoteDesktop() {
		host.Hostname = strings.TrimSuffix(strings.TrimPrefix(host.Hostname, "["), "]")
		if host.Port == 0 {
			host.Port = host.Protocol.DesktopPort()
		}
	}
	host.RDPDomain = strings.TrimSpace(host.RDPDomain)
	host.RDPCertificate = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(host.RDPCertificate), ":", ""))
	if host.Protocol != ProtocolSSH {
		host.SSHUseTmux = false
	}
	if host.Protocol == ProtocolSerial {
		if host.BaudRate <= 0 {
			host.BaudRate = 115200
		}
		if host.DataBits < 5 || host.DataBits > 8 {
			host.DataBits = 8
		}
		if host.StopBits != 1 && host.StopBits != 2 {
			host.StopBits = 1
		}
		switch host.Parity {
		case "none", "odd", "even", "mark", "space":
		default:
			host.Parity = "none"
		}
	}
	if host.Protocol == ProtocolET && host.ETPort == 0 {
		host.ETPort = 2022
	}
	if host.Label == "" {
		host.Label = host.Hostname
	}
	return host
}

// Address is the compact connection label shown in host rows.
func (h Host) Address() string {
	switch h.Protocol {
	case ProtocolLocal:
		return "localhost"
	case ProtocolSerial:
		return h.Hostname
	case ProtocolVNC, ProtocolRDP:
		h = NormalizeHost(h)
		return net.JoinHostPort(h.Hostname, strconv.Itoa(h.Port))
	}
	user := h.Username
	if user == "" {
		user = "user"
	}
	if h.Port > 0 && h.Port != 22 {
		return fmt.Sprintf("%s@%s:%d", user, h.Hostname, h.Port)
	}
	return fmt.Sprintf("%s@%s", user, h.Hostname)
}

// Matches reports whether the host matches a case-insensitive vault query.
func (h Host) Matches(query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(h.Label), query) ||
		strings.Contains(strings.ToLower(h.Hostname), query) ||
		strings.Contains(strings.ToLower(h.Group), query)
}
