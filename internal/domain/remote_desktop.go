package domain

import (
	"encoding/hex"
	"errors"
	"net/netip"
	"strings"
	"unicode"
)

const DesktopProxmox Protocol = "proxmox-console"

func (p Protocol) IsRemoteDesktop() bool { return p == ProtocolVNC || p == ProtocolRDP }

func (p Protocol) DesktopPort() int {
	switch p {
	case ProtocolVNC:
		return 5900
	case ProtocolRDP:
		return 3389
	default:
		return 0
	}
}

// RDPLogin supports both a separate domain and the usual DOMAIN\username entry.
func (h Host) RDPLogin() (username, domain string) {
	if prefix, user, ok := strings.Cut(h.Username, `\`); ok && h.RDPDomain == "" {
		return user, prefix
	}
	return h.Username, h.RDPDomain
}

func (h Host) ValidateRemoteDesktop() error {
	h = NormalizeHost(h)
	if h.Hostname == "" || strings.ContainsAny(h.Hostname, "/\\?#@[]") ||
		strings.ContainsFunc(h.Hostname, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return errors.New("Enter a remote desktop hostname or IP address without a port.")
	}
	if strings.Contains(h.Hostname, ":") {
		if _, err := netip.ParseAddr(h.Hostname); err != nil {
			return errors.New("Enter a remote desktop hostname or IP address without a port.")
		}
	}
	if h.Port < 1 || h.Port > 65535 {
		return errors.New("Remote desktop port must be between 1 and 65535.")
	}
	if h.Protocol == ProtocolRDP {
		user, _ := h.RDPLogin()
		if user == "" {
			return errors.New("Enter an RDP username.")
		}
		if h.RDPCertificate != "" {
			if _, err := hex.DecodeString(h.RDPCertificate); err != nil || len(h.RDPCertificate) != 64 {
				return errors.New("Enter a SHA-256 certificate fingerprint with 64 hexadecimal digits.")
			}
		}
	}
	return nil
}
