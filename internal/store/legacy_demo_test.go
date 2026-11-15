package store

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"netcatty/internal/domain"
)

func legacyDemoState() State {
	return State{
		Version: 3, Selected: "edge-1", Section: "hosts", Settings: domain.DefaultSettings(),
		Hosts: []domain.Host{
			domain.NormalizeHost(domain.Host{ID: "edge-1", Label: "Edge Gateway", Hostname: "edge-01.example.net", Username: "ops", Group: "Production", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "build-1", Label: "Build Runner", Hostname: "build-02.example.net", Username: "deploy", Group: "Production", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "db-1", Label: "Primary Database", Hostname: "db-01.example.net", Username: "dba", Group: "Production", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "lab-1", Label: "Home Lab", Hostname: "192.168.1.20", Username: "admin", Group: "Lab", Protocol: domain.ProtocolSSH}),
			domain.NormalizeHost(domain.Host{ID: "local", Label: "Local Terminal", Hostname: "localhost", Username: "local", Group: "Local", Protocol: domain.ProtocolLocal}),
		},
		Keys: []domain.SSHKey{{ID: "key-deploy", Label: "Deploy key", PublicKey: "ssh-ed25519 ... deploy@netcatty"}},
		Snippets: []domain.Snippet{
			{ID: "snippet-uptime", Label: "Check uptime", Command: "uptime"},
			{ID: "snippet-disk", Label: "Disk usage", Command: "df -h"},
		},
		Known: []domain.KnownHost{{ID: "known-edge", Hostname: "edge-01.example.net", Port: 22, KeyType: "ssh-ed25519"}},
		Ports: []domain.PortForward{{ID: "port-db", Label: "Database", HostID: "db-1", LocalPort: 5432, RemoteHost: "127.0.0.1", RemotePort: 5432}},
	}
}

func writeLegacyVault(t *testing.T, state State) (*Store, []byte) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return s, raw
}

func TestLegacyDemoCleanupBacksUpAndMigratesOnce(t *testing.T) {
	s, original := writeLegacyVault(t, legacyDemoState())
	state, found, err := s.Load()
	if err != nil || !found {
		t.Fatalf("load: found=%v err=%v", found, err)
	}
	if state.Version != currentVersion || state.Selected != "" ||
		len(state.Hosts)+len(state.Keys)+len(state.Snippets)+len(state.Known)+len(state.Ports) != 0 {
		t.Fatalf("demo data remains: %+v", state)
	}
	backup := s.Path() + ".before-demo-cleanup"
	raw, err := os.ReadFile(backup)
	if err != nil || !bytes.Equal(raw, original) {
		t.Fatal("original vault was not backed up exactly")
	}
	if info, err := os.Stat(backup); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatal("backup is not private")
	}
	// A later explicitly saved record is user data, even if it happens to
	// match the old sample. Version 4 must never repeat the deletion.
	state.Hosts = legacyDemoState().Hosts[:1]
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	reloaded, _, err := s.Load()
	if err != nil || len(reloaded.Hosts) != 1 {
		t.Fatal("cleanup repeated for a current vault")
	}
	raw, _ = os.ReadFile(backup)
	if !bytes.Equal(raw, original) {
		t.Fatal("backup was overwritten")
	}
}

func TestLegacyDemoCleanupPreservesEditedAndAddedRecords(t *testing.T) {
	original := legacyDemoState()
	original.Hosts[0].Password = "enc:v1:preserved-placeholder"
	original.Hosts[1].Tags = []string{"custom"}
	original.Hosts[2].Hostname = "real-database.example.org"
	original.Hosts[3].Label = "My server"
	original.Hosts[4].Username = "custom"
	original.Hosts = append(original.Hosts, domain.NormalizeHost(domain.Host{ID: "user-host", Label: "Edge Gateway", Hostname: "real.example.org"}))
	original.Keys[0].PrivateKey = "user-private-material"
	original.Snippets[0].Command = "uptime -p"
	original.Snippets[1].Tags = []string{"custom"}
	original.Known[0].Fingerprint = "SHA256:user-fingerprint"
	original.Settings.ThemeMode = domain.ThemeDark
	original.Settings.TerminalFontSize = 18
	// The exact original forward now belongs to the edited database host.
	s, _ := writeLegacyVault(t, original)
	got, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	got.Version = original.Version
	if !reflect.DeepEqual(got, original) {
		t.Fatal("migration changed user-owned fields or their references")
	}
	if _, err := os.Stat(s.Path() + ".before-demo-cleanup"); !os.IsNotExist(err) {
		t.Fatal("created a cleanup backup without removing any demo records")
	}
}

func TestLegacyDemoCleanupProtectsReferencedHostsAndKeys(t *testing.T) {
	state := legacyDemoState()
	state.Hosts = append(state.Hosts, domain.NormalizeHost(domain.Host{ID: "custom", Hostname: "custom.example.org", IdentityFileID: "key-deploy"}))
	state.Ports = append(state.Ports, domain.PortForward{ID: "custom-forward", HostID: "db-1", LocalPort: 8080, RemoteHost: "127.0.0.1", RemotePort: 80})
	s, _ := writeLegacyVault(t, state)
	got, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Hosts) != 2 || got.Hosts[0].ID != "db-1" || got.Hosts[1].ID != "custom" ||
		len(got.Keys) != 1 || got.Keys[0].ID != "key-deploy" || len(got.Ports) != 1 || got.Ports[0].ID != "custom-forward" {
		t.Fatal("cleanup orphaned a user reference")
	}
}

func TestLegacyDemoCleanupPreservesUserTabsAndSplitLayout(t *testing.T) {
	state := legacyDemoState()
	state.Hosts = append(state.Hosts, domain.NormalizeHost(domain.Host{ID: "custom", Hostname: "custom.example.org"}))
	state.OpenTabs = []domain.Session{
		{ID: "demo", HostID: "edge-1"},
		{ID: "user", HostID: "custom", RootID: "demo"},
		{ID: "local-tab", HostID: "local", RootID: "demo"},
	}
	state.Layouts = map[string]*domain.Pane{"demo": {
		Direction: domain.SplitVertical, Percent: 40, Children: []*domain.Pane{
			{SessionID: "demo"},
			{Direction: domain.SplitHorizontal, Percent: 63, Children: []*domain.Pane{{SessionID: "user"}, {SessionID: "local-tab"}}},
		},
	}}
	s, _ := writeLegacyVault(t, state)
	got, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.OpenTabs) != 2 || got.OpenTabs[0].ID != "user" || got.OpenTabs[0].RootID != "" ||
		got.OpenTabs[1].RootID != "user" || !got.OpenTabs[1].Local {
		t.Fatalf("user tabs were not preserved: %+v", got.OpenTabs)
	}
	if got.Layouts["demo"] != nil || got.Layouts["user"] == nil || got.Layouts["user"].Percent != 63 ||
		!reflect.DeepEqual(domain.PaneSessions(got.Layouts["user"]), []string{"user", "local-tab"}) {
		t.Fatal("remaining split layout was not preserved")
	}
}

func TestLegacyDemoCleanupBackupFailureLeavesVaultUntouched(t *testing.T) {
	s, original := writeLegacyVault(t, legacyDemoState())
	if err := os.Mkdir(s.Path()+".before-demo-cleanup", 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load(); err == nil {
		t.Fatal("cleanup proceeded without a recoverable backup")
	}
	raw, err := os.ReadFile(s.Path())
	if err != nil || !bytes.Equal(raw, original) {
		t.Fatal("failed cleanup changed the original vault")
	}
}
