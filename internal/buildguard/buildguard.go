// Package buildguard shares resource limits across local Netcatty build commands.
package buildguard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Limits struct {
	Jobs    int
	Timeout time.Duration
}

func FromEnv() (Limits, error) {
	limits := Limits{Jobs: 1, Timeout: 30 * time.Minute}
	if value := os.Getenv("NETCATTY_BUILD_JOBS"); value != "" {
		jobs, err := strconv.Atoi(value)
		if err != nil || jobs < 1 || jobs > runtime.NumCPU() {
			return Limits{}, fmt.Errorf("NETCATTY_BUILD_JOBS must be between 1 and %d", runtime.NumCPU())
		}
		limits.Jobs = jobs
	}
	if value := os.Getenv("NETCATTY_BUILD_TIMEOUT"); value != "" {
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return Limits{}, errors.New("NETCATTY_BUILD_TIMEOUT must be a positive duration, such as 30m")
		}
		limits.Timeout = duration
	}
	return limits, nil
}

// Start reserves the checkout before a command launches any tools. The OS
// releases the lock even if the build wrapper exits unexpectedly.
func (l Limits) Start(parent context.Context, root string) (context.Context, func(), error) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(root, ".mygo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, "netcatty-build.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	if err := lock(file); err != nil {
		file.Close()
		return nil, nil, err
	}
	signals, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(signals, l.Timeout)
	return ctx, func() { cancel(); stop(); file.Close() }, nil
}

// Temp gives child tools a build-owned directory on the checkout filesystem.
// A shell's TMPDIR may point at a RAM disk.
func Temp(root string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(filepath.Join(root, ".mygo"), "netcatty-work-")
}

func (l Limits) Env(base []string, flags, work string) []string {
	workers := strconv.Itoa(l.Jobs)
	if work == "" {
		panic("build temporary directory is required")
	}
	// os/exec uses the last value when an environment key is repeated.
	env := append([]string(nil), base...)
	env = append(env, "GOFLAGS="+strings.TrimSpace(flags+" -p="+workers),
		"GOMAXPROCS="+workers, "GOMEMLIMIT=768MiB",
		"TMPDIR="+work, "TMP="+work, "TEMP="+work, "GOTMPDIR="+work)
	// MyGo's Android build invokes Gradle. Limit its workers and prevent it
	// from leaving a reusable daemon running after the packaging command.
	gradle := envValue(base, "GRADLE_OPTS")
	gradle += " -Dorg.gradle.workers.max=" + workers + " -Dorg.gradle.parallel=false -Dorg.gradle.daemon=false"
	return append(env, "GRADLE_OPTS="+strings.TrimSpace(gradle))
}

func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		k, v, found := strings.Cut(env[i], "=")
		if found && (k == key || runtime.GOOS == "windows" && strings.EqualFold(k, key)) {
			return v
		}
	}
	return ""
}

func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 3 * time.Second
	configureCancel(cmd)
	return cmd
}

// Result keeps the deadline or interrupt visible when a killed tool reports
// only its exit status.
func Result(ctx context.Context, err error) error {
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return fmt.Errorf("build timed out (adjust NETCATTY_BUILD_TIMEOUT if needed): %w", ctx.Err())
	case context.Canceled:
		return fmt.Errorf("build canceled: %w", ctx.Err())
	default:
		return err
	}
}

var errBusy = errors.New("another Netcatty build is running in this checkout")
