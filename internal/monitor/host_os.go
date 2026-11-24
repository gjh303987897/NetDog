package monitor

import (
	"context"
	"strings"
	"time"

	"netdog/internal/domain"
)

// DetectHostOS identifies an authenticated target without sampling metrics.
// Restricted targets can return an empty value, or a kernel-only Linux icon.
func DetectHostOS(ctx context.Context, exec Executor) domain.HostOS {
	platform, err := detectPlatform(ctx, exec)
	if err != nil || ctx.Err() != nil {
		return ""
	}
	if platform != "linux" {
		return domain.ParseHostOS(platform)
	}

	// PVE is Debian-based, so os-release alone doesn't identify the node.
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	out, probeErr := exec(probe, "pveversion 2>/dev/null")
	cancel()
	if probeErr == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if version, ok := strings.CutPrefix(strings.TrimSpace(line), "pve-manager/"); ok &&
				len(version) != 0 && version[0] >= '0' && version[0] <= '9' {
				return domain.HostOSProxmox
			}
		}
	}
	out, err = exec(ctx, "cat /etc/os-release 2>/dev/null || cat /usr/lib/os-release")
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			key, value, _ := strings.Cut(line, "=")
			if key != "ID" {
				continue
			}
			os := domain.ParseHostOS(strings.Trim(strings.TrimSpace(value), `"'`))
			switch os {
			case domain.HostOSDebian, domain.HostOSUbuntu, domain.HostOSFedora,
				domain.HostOSArch, domain.HostOSAlpine, domain.HostOSRedHat, domain.HostOSOpenSUSE:
				return os
			}
		}
	}
	return domain.HostOSLinux
}
