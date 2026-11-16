package monitor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

type limitedOutput struct {
	mu       sync.Mutex
	data     []byte
	exceeded bool
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := min(len(p), MaxOutput-len(b.data))
	b.data = append(b.data, p[:n]...)
	b.exceeded = b.exceeded || n < len(p)
	return len(p), nil
}

func LocalExec(ctx context.Context, command string) ([]byte, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		// The collector supplies a fixed executable and Base64 payload, so no
		// intermediate cmd.exe is needed (or left alive on cancellation).
		parts := strings.Fields(command)
		if len(parts) == 0 {
			return nil, errors.New("empty system metrics command")
		}
		cmd = exec.CommandContext(ctx, parts[0], parts[1:]...)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", command)
	}
	configureProcess(cmd)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = 500 * time.Millisecond
	var output limitedOutput
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	if output.exceeded {
		err = errors.New("system metrics exceeded output limit")
	}
	return output.data, err
}
