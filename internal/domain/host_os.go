package domain

import "strings"

// HostOS identifies a system icon. An empty override selects automatic mode.
type HostOS string

const (
	HostOSUnknown  HostOS = "unknown"
	HostOSWindows  HostOS = "windows"
	HostOSMacOS    HostOS = "macos"
	HostOSFreeBSD  HostOS = "freebsd"
	HostOSLinux    HostOS = "linux"
	HostOSDebian   HostOS = "debian"
	HostOSProxmox  HostOS = "proxmox"
	HostOSUbuntu   HostOS = "ubuntu"
	HostOSFedora   HostOS = "fedora"
	HostOSArch     HostOS = "arch"
	HostOSAlpine   HostOS = "alpine"
	HostOSRedHat   HostOS = "rhel"
	HostOSOpenSUSE HostOS = "opensuse"
)

// ParseHostOS recognizes saved OS names and IDs reported by os-release.
func ParseHostOS(value string) HostOS {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "darwin", "mac", "mac os x":
		return HostOSMacOS
	case "arch linux", "archlinux":
		return HostOSArch
	case "redhat", "red hat enterprise linux":
		return HostOSRedHat
	case "opensuse-leap", "opensuse-tumbleweed", "opensuse-slowroll":
		return HostOSOpenSUSE
	}
	switch os := HostOS(value); os {
	case HostOSUnknown, HostOSWindows, HostOSMacOS, HostOSFreeBSD,
		HostOSLinux, HostOSDebian, HostOSProxmox, HostOSUbuntu, HostOSFedora,
		HostOSArch, HostOSAlpine, HostOSRedHat, HostOSOpenSUSE:
		return os
	default:
		return ""
	}
}

func (h Host) IconOS(localOS string) HostOS {
	if os := ParseHostOS(string(h.OSOverride)); os != "" {
		return os
	}
	if h.Protocol == ProtocolLocal {
		return ParseHostOS(localOS)
	}
	if os := ParseHostOS(string(h.DetectedOS)); os != "" {
		return os
	}
	return ParseHostOS(h.OS)
}
