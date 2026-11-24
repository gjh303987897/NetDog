package store

import (
	"os"
	"path/filepath"
	"testing"

	"netdog/internal/domain"
)

func TestHostIconMetadataRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(dir, "legacy.json")
	data := `{"hosts":[{"id":"host","hostname":"server.example","os":"linux","osOverride":"freebsd"}]}`
	if err := os.WriteFile(export, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportVault(export); err != nil {
		t.Fatal(err)
	}
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	host := &state.Hosts[0]
	if host.OS != "linux" || host.IconOS("windows") != domain.HostOSFreeBSD {
		t.Fatalf("legacy icon metadata changed: %+v", *host)
	}
	host.OSOverride = ""
	host.DetectedOS = domain.HostOSDebian
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	restored, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := restored.Hosts[0]; got.OS != "linux" || got.OSOverride != "" || got.IconOS("windows") != domain.HostOSDebian {
		t.Fatalf("automatic icon not restored: %+v", got)
	}
}
