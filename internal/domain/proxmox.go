package domain

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const ProxmoxMaxCABytes = 256 << 10

// ProxmoxConnection describes a device-local PVE API connection.
type ProxmoxConnection struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Endpoint    string            `json:"endpoint"`
	TokenID     string            `json:"tokenId"`
	TokenSecret string            `json:"tokenSecret"`
	CA          string            `json:"ca,omitempty"`
	JumpHostID  string            `json:"jumpHostId,omitempty"`
	NodeHostID  string            `json:"nodeHostId,omitempty"`
	NodeHosts   map[string]string `json:"nodeHosts,omitempty"`
	GuestHosts  map[string]string `json:"guestHosts,omitempty"`
}

var proxmoxTokenID = regexp.MustCompile(`^[^@!\s=]+@[^@!\s=]+![^@!\s=]+$`)

func (p ProxmoxConnection) Normalize() (ProxmoxConnection, error) {
	p.Name = strings.TrimSpace(p.Name)
	endpoint, err := ProxmoxEndpoint(p.Endpoint)
	if err != nil {
		return p, err
	}
	p.Endpoint = endpoint.String()
	if p.Name == "" {
		p.Name = endpoint.Hostname()
	}
	p.TokenID, p.TokenSecret = strings.TrimSpace(p.TokenID), strings.TrimSpace(p.TokenSecret)
	if len(p.TokenID) > 512 || !proxmoxTokenID.MatchString(p.TokenID) ||
		strings.ContainsFunc(p.TokenID, invalidProxmoxTokenChar) {
		return p, errors.New("Enter a Proxmox API token ID in the form user@realm!token.")
	}
	if p.TokenSecret == "" || len(p.TokenSecret) > 512 ||
		strings.ContainsFunc(p.TokenSecret, invalidProxmoxTokenChar) {
		return p, errors.New("Enter a valid Proxmox API token secret.")
	}
	if len(p.CA) > ProxmoxMaxCABytes {
		return p, errors.New("The Proxmox CA certificate file is too large.")
	}
	return p, nil
}

func invalidProxmoxTokenChar(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || r == '='
}

// ProxmoxEndpoint accepts a management address or HTTPS origin. The default
// port is 8006, including when the caller omits the port in an HTTPS URL.
func ProxmoxEndpoint(address string) (*url.URL, error) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		if net.ParseIP(address) != nil && strings.Contains(address, ":") {
			address = "[" + address + "]"
		}
		address = "https://" + address
	}
	endpoint, err := url.Parse(address)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" ||
		endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery ||
		strings.Contains(address, "#") || (endpoint.Path != "" && endpoint.EscapedPath() != "/") {
		return nil, errors.New("Enter a Proxmox HTTPS address without a path or credentials.")
	}
	host, port := endpoint.Hostname(), endpoint.Port()
	if strings.ContainsAny(host, ":%") && net.ParseIP(host) == nil {
		return nil, errors.New("Enter a Proxmox HTTPS address without a path or credentials.")
	}
	if port == "" {
		port = "8006"
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return nil, errors.New("Proxmox port must be between 1 and 65535.")
	}
	return &url.URL{Scheme: "https", Host: net.JoinHostPort(host, strconv.Itoa(number))}, nil
}

// ProxmoxGuestKey is stable when a VM or container moves to another node.
func ProxmoxGuestKey(kind string, vmid int) string {
	if (kind != "qemu" && kind != "lxc") || vmid < 100 || vmid > 999999999 {
		return ""
	}
	return kind + "/" + strconv.Itoa(vmid)
}
