package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"netcatty/internal/domain"
)

func writeSSHConfigTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadSSHConfigResolution(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".ssh")
	source := filepath.Join(dir, "config")
	writeSSHConfigTestFile(t, source, `
Include ~/.ssh/hosts/*.conf
Host PROD prod
  HostName = "%h.internal" # inline comment
  ProxyJump gate,ssh://second@[2001:db8::5]:2203
  IdentityFile "~/.ssh/prod # key"
Match host *.internal
  Port 2204
Host * !PROD
  User fallback
Host *
  User root
  Port 3333
  IdentityFile ~/.ssh/default_key
`)
	writeSSHConfigTestFile(t, filepath.Join(dir, "hosts/b.conf"), `
Host gate
  HostName later.example.net
  User later
`)
	writeSSHConfigTestFile(t, filepath.Join(dir, "hosts/.hidden.conf"), "ProxyJump wrong\nHost hidden\n")
	writeSSHConfigTestFile(t, filepath.Join(dir, "hosts/a.conf"), `
Host gate
  HostName first.example.net
  User jump
  Port 2202
  IdentityFile ~/.ssh/gate
Host excluded !excluded
  HostName unused
`)
	rows, err := ReadSSHConfig(source, home, "local", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Alias != "gate" || rows[1].Alias != "PROD" || rows[2].Alias != "prod" {
		t.Fatalf("unexpected aliases: %+v", rows)
	}
	target := rows[1]
	if target.Issue != "" || len(target.Route) != 3 {
		t.Fatalf("unexpected target: %+v", target)
	}
	gate, hop, prod := target.Route[0].Host, target.Route[1].Host, target.Route[2].Host
	if gate.Hostname != "first.example.net" || gate.Username != "jump" || gate.Port != 2202 ||
		hop.Hostname != "2001:db8::5" || hop.Username != "second" || hop.Port != 2203 ||
		prod.Hostname != "prod.internal" || prod.Username != "root" || prod.Port != 2204 ||
		rows[2].Route[2].Host.Username != "fallback" {
		t.Fatalf("wrong effective settings: %+v", rows)
	}
	if got := strings.Join(target.Route[0].IdentityFiles, ","); got != "~/.ssh/gate,~/.ssh/default_key" {
		t.Fatalf("jump identity hints = %q", got)
	}
	if got := strings.Join(target.Route[2].IdentityFiles, ","); got != "~/.ssh/prod # key,~/.ssh/default_key" {
		t.Fatalf("target identity hints = %q", got)
	}
}

func TestReadSSHConfigSkipsUnresolvedConnections(t *testing.T) {
	source := filepath.Join(t.TempDir(), "config")
	writeSSHConfigTestFile(t, source, `
Host cmd
  ProxyCommand /path/to/command %h
  ProxyJump ignored
Host quoted-none
  ProxyCommand "none"
Host cycle
  ProxyJump gateway
Host gateway
  ProxyJump cycle
Host blocked
Match originalhost=blocked exec "/path/to/command"
  ProxyJump maybe
Host cleared
  ProxyJump none
  ProxyCommand /path/to/command
Host more
  Include ../other-config
Host invalid
  Port 65536
`)
	rows, err := ReadSSHConfig(source, "", "local", true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"cmd": "ProxyCommand", "quoted-none": "ProxyCommand", "cycle": "cycle", "gateway": "cycle", "blocked": "Match", "cleared": "", "more": "outside", "invalid": "invalid"}
	if len(rows) != len(want) {
		t.Fatalf("unexpected aliases: %+v", rows)
	}
	for _, row := range rows {
		if issue, ok := want[row.Alias]; !ok || !strings.Contains(row.Issue, issue) || (row.Issue == "") != (len(row.Route) == 1) {
			t.Errorf("unexpected entry: %+v", row)
		}
	}
	// Mobile document pickers expose only the selected document.
	writeSSHConfigTestFile(t, source, "Include config.d/*.conf\n")
	if _, err := ReadSSHConfig(source, "", "", false); err == nil || !strings.Contains(err.Error(), "self-contained") {
		t.Fatalf("expected a self-contained config message, got %v", err)
	}
}

func TestSSHConfigImportVaultRoundTrip(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "config")
	writeSSHConfigTestFile(t, source, `
Host target
  HostName target.internal
  User deploy
  ProxyJump bastion
  IdentityFile ~/.ssh/deploy
Host bastion
  HostName bastion.example
  User ops
`)
	entries, err := ReadSSHConfig(source, "", "", false)
	if err != nil || len(entries) != 2 || entries[0].Issue != "" {
		t.Fatalf("preview: %+v, %v", entries, err)
	}
	s, err := Open(filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatal(err)
	}
	const password = "test-private-password"
	state := State{Hosts: []domain.Host{{ID: "old", Label: "bastion", Hostname: "bastion.example", Username: "ops", Password: password}}}
	state.Hosts, _ = domain.MergeSSHConfig(state.Hosts, entries[:1])
	if err := s.Save(state); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.Path())
	if err != nil || strings.Contains(string(data), password) || strings.Contains(string(data), "~/.ssh/deploy") {
		t.Fatalf("credential or device path in persisted preview: %v", err)
	}
	saved, _, err := s.Load()
	if err != nil || len(saved.Hosts) != 2 || saved.Hosts[0].Password != password || saved.Hosts[1].JumpHostID != "old" {
		t.Fatalf("did not round-trip the imported route and existing credential: %v", err)
	}
	if _, added := domain.MergeSSHConfig(saved.Hosts, entries); added != 0 {
		t.Fatalf("re-import added %d hosts", added)
	}
}
