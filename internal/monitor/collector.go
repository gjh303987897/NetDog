// Package monitor collects read-only system metrics locally or over an existing
// authenticated SSH transport. It has no dependency on views.
package monitor

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"netdog/internal/domain"
)

const MaxOutput = 512 << 10

var errUnsupportedPlatform = errors.New("target OS is unsupported or system commands are restricted")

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

func detectPlatform(ctx context.Context, exec Executor) (string, error) {
	out, err := exec(ctx, "uname -s")
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			switch kernel := strings.TrimSpace(line); kernel {
			case "Linux", "Darwin", "FreeBSD":
				return strings.ToLower(kernel), nil
			}
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	out, err = exec(ctx, PowerShell("if ([Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT) { [Console]::Write('NETDOG_WINDOWS') } else { exit 1 }"))
	if err == nil && strings.TrimSpace(string(out)) == "NETDOG_WINDOWS" {
		return "windows", nil
	}
	return "", errUnsupportedPlatform
}

func (c *Collector) detect(ctx context.Context) error {
	platform, err := detectPlatform(ctx, c.exec)
	if err != nil {
		return err
	}
	if platform == "freebsd" {
		return errUnsupportedPlatform
	}
	c.platform = platform
	return nil
}

func (c *Collector) Sample(ctx context.Context) (domain.SystemSnapshot, error) {
	return c.SampleWith(ctx, SampleOptions{GPU: true})
}

type SampleOptions struct {
	GPU             bool
	MemoryBandwidth bool
}

func (c *Collector) SampleWith(ctx context.Context, options SampleOptions) (domain.SystemSnapshot, error) {
	if c.platform == "" {
		if err := c.detect(ctx); err != nil {
			return domain.SystemSnapshot{}, err
		}
	}
	var command string
	switch c.platform {
	case "linux":
		command = linuxScript
		if !options.GPU {
			command = linuxMetricsScript + endMetricsScript
		}
	case "darwin":
		command = darwinScript
		if !options.GPU {
			command = darwinMetricsScript + endMetricsScript
		}
	case "windows":
		script := windowsScript
		if !options.GPU {
			script = "$skipGPU = $true\n" + script
		}
		command = PowerShell(script)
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
	if options.MemoryBandwidth && c.platform == "linux" {
		call, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if data, err := c.exec(call, linuxMemoryBandwidthScript); err == nil && len(data) <= MaxOutput {
			sample.Memory.ReadRate, sample.Memory.WriteRate = parseMemoryBandwidth(string(data))
		}
	}
	return sample, nil
}
