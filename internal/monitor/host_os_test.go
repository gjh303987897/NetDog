package monitor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"netdog/internal/domain"
)

func TestDetectHostOS(t *testing.T) {
	for _, tc := range []struct {
		name, uname, release, pve string
		windows                   bool
		want                      domain.HostOS
	}{
		{name: "Debian", uname: "Linux\n", release: "NAME=\"Debian GNU/Linux\"\nID=\"debian\"\n", want: domain.HostOSDebian},
		{name: "Proxmox node", uname: "Linux\n", release: "ID=debian\n", pve: "pve-manager/9.0.1/aabbcc (running kernel: 6.14.1-pve)\n", want: domain.HostOSProxmox},
		{name: "unrelated pveversion output", uname: "Linux\n", release: "ID=debian\n", pve: "not a PVE node\n", want: domain.HostOSDebian},
		{name: "openSUSE variant", uname: "Linux\n", release: "ID=opensuse-tumbleweed\r\n", want: domain.HostOSOpenSUSE},
		{name: "unlisted distro", uname: "Linux\n", release: "ID=custom\nID_LIKE=debian\n", want: domain.HostOSLinux},
		{name: "restricted release file", uname: "Linux\n", want: domain.HostOSLinux},
		{name: "macOS", uname: "Darwin\n", want: domain.HostOSMacOS},
		{name: "FreeBSD", uname: "FreeBSD\n", want: domain.HostOSFreeBSD},
		{name: "Windows", windows: true, want: domain.HostOSWindows},
		{name: "restricted target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			os := DetectHostOS(t.Context(), func(_ context.Context, command string) ([]byte, error) {
				switch {
				case command == "uname -s" && tc.uname != "":
					return []byte(tc.uname), nil
				case command == "pveversion 2>/dev/null" && tc.pve != "":
					return []byte(tc.pve), nil
				case strings.HasPrefix(command, "cat /etc/os-release") && tc.release != "":
					return []byte(tc.release), nil
				case strings.HasPrefix(command, "powershell.exe ") && tc.windows:
					return []byte("NETDOG_WINDOWS"), nil
				}
				return nil, errors.New("command unavailable")
			})
			if os != tc.want {
				t.Errorf("DetectHostOS = %q, want %q", os, tc.want)
			}
		})
	}
}
