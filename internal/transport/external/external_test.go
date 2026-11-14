package external

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"netcatty/internal/domain"
)

func fakeClient(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestBuildMosh(t *testing.T) {
	fakeClient(t, "mosh")
	command, err := BuildMosh(domain.Host{Username: "ops", Hostname: "example.net", Port: 2222})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(command.Args, []string{"--ssh=ssh -p 2222", "--", "ops@example.net"}) {
		t.Fatalf("args = %v", command.Args)
	}
}

func TestBuildET(t *testing.T) {
	fakeClient(t, "et")
	command, err := BuildET(domain.Host{Username: "ops", Hostname: "example.net", ETPort: 2023})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(command.Args, []string{"--port", "2023", "ops@example.net"}) {
		t.Fatalf("args = %v", command.Args)
	}
}

func TestMissingClient(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := BuildMosh(domain.Host{Hostname: "example.net"}); err == nil {
		t.Fatal("missing mosh accepted")
	}
	if _, err := BuildET(domain.Host{Hostname: "example.net"}); err == nil {
		t.Fatal("missing et accepted")
	}
}
