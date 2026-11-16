package ssh

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"netcatty/internal/testutil/sshtest"
)

func TestBoundedExecCancellationKeepsTerminalAlive(t *testing.T) {
	entered := make(chan struct{})
	server := sshtest.StartWithExec(t, "exec-target", nil, func(ctx context.Context, command string) (string, uint32) {
		if command == "slow" {
			close(entered)
			<-ctx.Done()
			return "", 0
		}
		return strings.Repeat("x", 4096), 0
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := Dial(ctx, server.Host, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if output, err := conn.ExecLimited(ctx, "large", 128); err == nil || len(output) != 128 {
		t.Fatalf("output limit: len=%d err=%v", len(output), err)
	}
	sample, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := conn.ExecLimited(sample, "slow", 128); done <- err }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("exec did not start")
	}
	stop()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("exec ignored cancellation")
	}
	if _, err := conn.Write([]byte("PTY survives")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("PTY survives"))
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "PTY survives" {
		t.Fatalf("PTY closed: %q %v", buf, err)
	}
}
