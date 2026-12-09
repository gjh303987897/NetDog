package app

import (
	"testing"
	"time"

	"netdog/internal/domain"
	"netdog/internal/store"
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

func TestSyncKeepsUIColorSchemeOnThisDevice(t *testing.T) {
	app := New()
	defer app.CloseAll()
	app.Settings.ColorScheme = domain.ColorSchemeCustom
	app.Settings.CustomAccent = "#12ab34"
	app.Settings.InterfaceFont = domain.InterfaceFontInter
	app.Settings.TerminalFont = domain.TerminalFontJetBrainsMonoNL
	portable := app.portableState().Settings
	if portable.ColorScheme != "" || portable.CustomAccent != "" || portable.InterfaceFont != "" || portable.TerminalFont != "" {
		t.Fatal("appearance preferences were included in metadata sync")
	}
	incoming := store.State{Settings: domain.Settings{ColorScheme: domain.ColorSchemeCustom, CustomAccent: "#ff12ab"}}
	app.applySyncedState(incoming, time.Unix(200, 0))
	if app.Settings.ColorScheme != domain.ColorSchemeCustom || app.Settings.CustomAccent != "#12ab34" ||
		app.Settings.InterfaceFont != domain.InterfaceFontInter ||
		app.Settings.TerminalFont != domain.TerminalFontJetBrainsMonoNL {
		t.Fatal("sync overwrote the device's appearance preferences")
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

func TestSyncKeepsFilePreviewPreferenceOnThisDevice(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		app := New()
		app.Settings.FilePreviewDisabled = disabled
		if app.portableState().Settings.FilePreviewDisabled {
			t.Fatal("file preview preference was included in metadata sync")
		}
		incoming := store.State{Settings: domain.DefaultSettings()}
		incoming.Settings.FilePreviewDisabled = !disabled
		app.applySyncedState(incoming, time.Unix(200, 0))
		if app.Settings.FilePreviewDisabled != disabled {
			t.Fatal("sync overwrote the device's file preview preference")
		}
		app.CloseAll()
	}
}

func TestSyncKeepsTerminalRenderingPreferenceOnThisDevice(t *testing.T) {
	app := New()
	defer app.CloseAll()
	app.Settings.TerminalOutputDisabled = true
	app.Settings.TerminalEnhancementsDisabled = true
	app.Settings.SetTerminalCommandOutputEnabled("ls", false)
	portable := app.portableState().Settings
	if portable.TerminalOutputDisabled || portable.TerminalEnhancementsDisabled || portable.TerminalCommandOutputDisabled != nil {
		t.Fatal("terminal rendering preference was included in metadata sync")
	}
	incoming := domain.DefaultSettings()
	incoming.SetTerminalCommandOutputEnabled("df", false)
	app.applySyncedState(store.State{Settings: incoming}, time.Unix(200, 0))
	if !app.Settings.TerminalOutputDisabled || !app.Settings.TerminalEnhancementsDisabled ||
		app.Settings.TerminalCommandOutputEnabled("ls") || !app.Settings.TerminalCommandOutputEnabled("df") {
		t.Fatal("sync overwrote the device's terminal rendering preference")
	}
}

func TestSyncKeepsFileManagerModeOnThisDevice(t *testing.T) {
	app := New()
	defer app.CloseAll()
	app.Settings.FileManagerMode = domain.FileManagerTerminal
	if app.portableState().Settings.FileManagerMode != "" {
		t.Fatal("file manager mode was included in metadata sync")
	}
	incoming := store.State{Settings: domain.Settings{FileManagerMode: domain.FileManagerGraphical}}
	app.applySyncedState(incoming, time.Unix(200, 0))
	if app.Settings.FileManagerMode != domain.FileManagerTerminal {
		t.Fatal("sync overwrote the device's file manager mode")
	}
}
