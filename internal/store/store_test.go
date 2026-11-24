package store

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"netdog/internal/domain"
)

func TestRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := State{
		Section:  "hosts",
		Hosts:    []domain.Host{{ID: "one", Label: "One", Hostname: "one.example.net", Username: "ops"}},
		Keys:     []domain.SSHKey{{ID: "key", Label: "Key"}},
		Snippets: []domain.Snippet{{ID: "snippet", Label: "Ping", Command: "ping"}},
		Known:    []domain.KnownHost{{ID: "known", Hostname: "one.example.net", Port: 22}},
		Ports:    []domain.PortForward{{ID: "port", Label: "Web", LocalPort: 8080, RemotePort: 80}},
		OpenTabs: []domain.Session{{ID: "tab", Title: "Shell", CustomTitle: "Build console"}},
	}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !found || got.Hosts[0].Port != 22 || got.Hosts[0].Label != "One" || len(got.Keys) != 1 || len(got.Snippets) != 1 || len(got.Known) != 1 || len(got.Ports) != 1 {
		t.Fatalf("loaded = %+v, found=%v", got, found)
	}
	if !reflect.DeepEqual(got.OpenTabs, want.OpenTabs) {
		t.Fatalf("loaded tabs = %+v, want %+v", got.OpenTabs, want.OpenTabs)
	}
}

func TestLayoutProportionsBackwardCompatibility(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Version 3 vaults created before resizable panes have no percent field.
	legacy := `{"version":3,"layouts":{"a":{"direction":"vertical","children":[{"sessionId":"a"},{"sessionId":"b"}]}}}`
	if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Layouts["a"].Percent != 50 {
		t.Fatalf("legacy split = %+v", state.Layouts["a"])
	}
	state.Layouts["a"].Percent = 68
	state.Layouts["broken"] = &domain.Pane{Direction: domain.SplitHorizontal, Children: []*domain.Pane{nil, {SessionID: "c"}}}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Layouts["a"].Percent != 68 || loaded.Layouts["broken"] != nil {
		t.Fatalf("loaded layouts = %+v", loaded.Layouts)
	}
}

func TestMissingFile(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.Load(); err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestRetiredTitleBarPreference(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Existing vaults load through migration. Old title bar preferences
	// are ignored and disappear on save while other settings/data survive.
	for _, mode := range []string{"", "auto", "system", "integrated", "future-mode"} {
		legacy := `{"version":3,"hosts":[{"id":"one","label":"One","hostname":"one.example.net"}],"settings":{"titleBarMode":"` + mode + `","themeMode":"dark","terminalFontSize":16,"verifyHostKeys":true}}`
		if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		loaded, found, err := s.Load()
		if err != nil || !found || loaded.Settings.ThemeMode != domain.ThemeDark || loaded.Settings.TerminalFontSize != 16 || !loaded.Settings.VerifyHostKeys || len(loaded.Hosts) != 1 {
			t.Fatalf("legacy loaded=%+v found=%v err=%v", loaded.Settings, found, err)
		}
		if err := s.Save(loaded); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(s.Path())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "titleBarMode") {
			t.Fatal("retired title bar preference was saved again")
		}
		reloaded, _, err := s.Load()
		if err != nil || !reflect.DeepEqual(reloaded.Settings, loaded.Settings) || len(reloaded.Hosts) != 1 || reloaded.Hosts[0].Label != "One" {
			t.Fatalf("vault did not survive removal of the retired preference: %v", err)
		}
	}
}

func TestLegacyAISettingsDoNotBlockVaultLoad(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"version":4,"hosts":[{"id":"one","label":"One","hostname":"one.example.net"}],"settings":{"themeMode":"dark","aiBaseUrl":"https://example.net","aiModel":"legacy","aiApiKey":"enc:go:v1:invalid","aiWriteApproval":true}}`
	if err := os.WriteFile(s.Path(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	state, found, err := s.Load()
	if err != nil || !found {
		t.Fatalf("load legacy vault: found=%v err=%v", found, err)
	}
	if len(state.Hosts) != 1 || state.Hosts[0].ID != "one" || state.Settings.ThemeMode != domain.ThemeDark {
		t.Fatal("loading a vault with retired settings lost host data or preferences")
	}
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"aiBaseUrl", "aiModel", "aiApiKey", "aiWriteApproval"} {
		if strings.Contains(string(raw), `"`+key+`"`) {
			t.Errorf("retired setting %s was saved again", key)
		}
	}
}

func TestCredentialsEncryptedAtRest(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	want := State{Hosts: []domain.Host{{
		ID: "one", Hostname: "one.example.net", Password: "hunter2", PrivateKey: "PRIVATE", Passphrase: "open sesame",
	}}}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, plaintext := range []string{"hunter2", "PRIVATE", "open sesame"} {
		if strings.Contains(string(raw), plaintext) {
			t.Fatalf("state file leaks %q: %s", plaintext, raw)
		}
	}
	got, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	host := got.Hosts[0]
	if host.Password != "hunter2" || host.PrivateKey != "PRIVATE" || host.Passphrase != "open sesame" {
		t.Fatalf("host = %+v", host)
	}
	if !strings.Contains(string(raw), encryptedPrefix) {
		t.Fatal("state file has no encrypted values")
	}
}

func TestLegacyEncPlaceholderPassesThrough(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(State{Hosts: []domain.Host{{ID: "one", Hostname: "one.example.net", Password: "enc:v1:legacy"}}}); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Hosts[0].Password != "enc:v1:legacy" {
		t.Fatalf("password = %q", got.Hosts[0].Password)
	}
}

func TestRevisionHistory(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRevision(State{Hosts: []domain.Host{{ID: "one", Hostname: "one"}}}); err != nil {
		t.Fatal(err)
	}
	revisions, err := s.Revisions()
	if err != nil || len(revisions) != 1 {
		t.Fatalf("revisions=%v err=%v", revisions, err)
	}
	state, err := s.LoadRevision(revisions[0].Name)
	if err != nil || len(state.Hosts) != 1 || state.Hosts[0].ID != "one" {
		t.Fatalf("state=%+v err=%v", state, err)
	}
}

func TestSaveReplacesAtomically(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(State{Section: "hosts"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(State{Section: "settings"}); err != nil {
		t.Fatal(err)
	}
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Section != "settings" {
		t.Fatalf("section = %q", state.Section)
	}
	if _, err := os.Stat(s.Path() + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temporary state file remains")
	}
}

func TestImportVaultExport(t *testing.T) {
	source := filepath.Join(t.TempDir(), "export.json")
	if err := os.WriteFile(source, []byte(`{"hosts":[{"id":"a","label":"Alpha","hostname":"alpha.example.net","username":"ops","password":"enc:v1:secret"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	count, err := s.ImportVault(source)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d", count)
	}
	state, _, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.Hosts[0].Port != 22 || state.Hosts[0].Password != "enc:v1:secret" {
		t.Fatalf("host = %+v", state.Hosts[0])
	}
}
