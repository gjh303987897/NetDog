package app

import (
	"testing"
	"time"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

func TestPortableStateStripsSecrets(t *testing.T) {
	app := newTestApp()
	app.Hosts[0].Password = "password"
	app.Hosts[0].PrivateKey = "private"
	app.Keys[0].PrivateKey = "key"
	app.Settings.SyncToken = "token"
	state := app.portableState()
	if state.Hosts[0].Password != "" || state.Hosts[0].PrivateKey != "" || state.Keys[0].PrivateKey != "" || state.Settings.SyncToken != "" {
		t.Fatalf("state leaks secrets: %+v", state)
	}
}

func TestApplySyncedStateKeepsLocalSecrets(t *testing.T) {
	app := newTestApp()
	app.Hosts[0].Password = "local-password"
	app.Keys[0].PrivateKey = "local-key"
	app.Settings.SyncToken = "token"
	state := store.State{
		Hosts:    []domain.Host{{ID: app.Hosts[0].ID, Label: "Remote label", Hostname: app.Hosts[0].Hostname}},
		Settings: domain.DefaultSettings(),
		Keys:     []domain.SSHKey{{ID: app.Keys[0].ID, Label: "Remote key"}},
	}
	app.applySyncedState(state, time.Unix(200, 0))
	if app.Hosts[0].Password != "local-password" || app.Hosts[0].Label != "Remote label" {
		t.Fatalf("host = %+v", app.Hosts[0])
	}
	if app.Keys[0].PrivateKey != "local-key" || app.Settings.SyncToken != "token" {
		t.Fatalf("key/settings not preserved")
	}
	if app.Settings.SyncUpdatedAt != 200 {
		t.Fatalf("updated = %d", app.Settings.SyncUpdatedAt)
	}
}
