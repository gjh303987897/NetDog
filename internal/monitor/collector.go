// Package monitor collects read-only system metrics locally or over an existing
// authenticated SSH transport. It has no dependency on views or plugin runtime.
package monitor

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"netcatty/internal/domain"
)

const MaxOutput = 512 << 10

type Executor func(context.Context, string) ([]byte, error)

// Collector belongs to a single sampling worker and target.
type Collector struct {
	exec     Executor
	platform string
	previous domain.SystemSnapshot
	cpuTotal uint64
	cpuIdle  uint64
}

func New(exec Executor, platform string) *Collector {
	return &Collector{exec: exec, platform: platform}
}

func PowerShell(script string) string {
	words := utf16.Encode([]rune(script))
	data := make([]byte, 2*len(words))
	for i, word := range words {
		binary.LittleEndian.PutUint16(data[2*i:], word)
	}
	return "powershell.exe -NoLogo -NoProfile -NonInteractive -EncodedCommand " + base64.StdEncoding.EncodeToString(data)
}

func (c *Collector) detect(ctx context.Context) error {
	out, err := c.exec(ctx, "uname -s")
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			switch strings.TrimSpace(line) {
			case "Linux":
				c.platform = "linux"
				return nil
			case "Darwin":
				c.platform = "darwin"
				return nil
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	out, err = c.exec(ctx, PowerShell("if ([Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT) { [Console]::Write('NETCATTY_WINDOWS') } else { exit 1 }"))
	if err == nil && strings.TrimSpace(string(out)) == "NETCATTY_WINDOWS" {
		c.platform = "windows"
		return nil
	}
	return fmt.Errorf("target OS is unsupported or system commands are restricted")
}

func (c *Collector) Sample(ctx context.Context) (domain.SystemSnapshot, error) {
	if c.platform == "" {
		if err := c.detect(ctx); err != nil {
			return domain.SystemSnapshot{}, err
		}
	}
	var command string
	switch c.platform {
	case "linux":
		command = linuxScript
	case "darwin":
		command = darwinScript
	case "windows":
		command = PowerShell(windowsScript)
	default:
		return domain.SystemSnapshot{}, fmt.Errorf("unsupported target OS: %s", c.platform)
	}
	out, err := c.exec(ctx, command)
	if ctx.Err() != nil {
		return domain.SystemSnapshot{}, ctx.Err()
	}
	if err != nil {
		return domain.SystemSnapshot{}, fmt.Errorf("system metrics command failed: %w", err)
	}
	if len(out) > MaxOutput {
		return domain.SystemSnapshot{}, fmt.Errorf("system metrics exceeded output limit")
	}
	var sample domain.SystemSnapshot
	switch c.platform {
	case "linux":
		sample, err = c.parseLinux(string(out))
	case "darwin":
		sample, err = parseDarwin(string(out))
	case "windows":
		sample, err = c.parseWindows(out)
	}
	if err != nil {
		return domain.SystemSnapshot{}, err
	}
	sample.Platform = c.platform
	sample.At = time.Now()
	sample.ApplyRates(c.previous)
	c.previous = sample
	return sample, nil
}
