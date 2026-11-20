package buildguard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildLockAndEnvironment(t *testing.T) {
	t.Setenv("NETCATTY_BUILD_JOBS", "")
	t.Setenv("NETCATTY_BUILD_TIMEOUT", "")
	limits, err := FromEnv()
	if err != nil || limits.Jobs != 1 || limits.Timeout != 30*time.Minute {
		t.Fatalf("unexpected limits: %+v, %v", limits, err)
	}
	root := t.TempDir()
	ctx, finish, err := limits.Start(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if finish != nil {
			finish()
		}
	}()
	if _, release, err := limits.Start(t.Context(), root); !errors.Is(err, errBusy) {
		if release != nil {
			release()
		}
		t.Fatalf("a second build was not rejected: %v", err)
	}
	work, err := Temp(root)
	if err != nil {
		t.Fatal(err)
	}
	cmd := Command(ctx, "go", "version")
	cmd.Env = limits.Env([]string{"GOMAXPROCS=20", "GOTMPDIR=/dev/shm", "GRADLE_OPTS=-Dcustom=true"}, "-p=20 -tags=test", work)
	env := cmd.Environ()
	for k, want := range map[string]string{"GOFLAGS": "-p=20 -tags=test -p=1", "GOMAXPROCS": "1", "GOMEMLIMIT": "768MiB", "GOTMPDIR": work, "TMPDIR": work, "GRADLE_OPTS": "-Dcustom=true -Dorg.gradle.workers.max=1 -Dorg.gradle.parallel=false -Dorg.gradle.daemon=false"} {
		if got := envValue(env, k); got != want {
			t.Errorf("%s=%q, want %q", k, got, want)
		}
	}
	finish()
	finish = nil
	_, release, err := limits.Start(t.Context(), root)
	if err != nil {
		t.Fatalf("lock was not released: %v", err)
	}
	release()
}

func TestBuildCancelStopsDescendants(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil || filepath.Separator != '/' {
		t.Skip("requires a Unix shell")
	}
	root := t.TempDir()
	ready, survived := filepath.Join(root, "ready"), filepath.Join(root, "survived")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := Command(ctx, shell, "-c", `( touch "$1"; sleep 1; touch "$2" ) & wait`, "child", ready, survived)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("child exited before starting: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(Result(ctx, err), context.Canceled) {
			t.Fatalf("wrong cancel result: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("build did not stop on cancellation")
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := os.Stat(survived); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("build descendant survived: %v", err)
	}
}

func TestBuildDeadlineReleasesCheckout(t *testing.T) {
	root := t.TempDir()
	limits := Limits{Jobs: 1, Timeout: 15 * time.Millisecond}
	ctx, finish, err := limits.Start(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	<-ctx.Done()
	if err := Result(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	finish()
	if _, finish, err := limits.Start(t.Context(), root); err != nil {
		t.Fatal(err)
	} else {
		finish()
	}
}
