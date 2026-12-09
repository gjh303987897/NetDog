package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/store"
	syncservice "netdog/internal/sync"
)

// SyncStatus returns the last sync message.
func (a *App) SyncStatus() string {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	if a.syncError != "" {
		return a.T(a.syncError)
	}
	return a.syncStatus.Text(a.Locale())
}

// SyncFailed reports whether the last sync failed.
func (a *App) SyncFailed() bool {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	return a.syncError != ""
}

func (a *App) syncNotification() (string, string, uint64) {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	if a.syncing {
		return "", "", a.syncRevision
	}
	if a.syncError != "" {
		return a.T(a.syncError), notificationError, a.syncRevision
	}
	return a.syncStatus.Text(a.Locale()), notificationSuccess, a.syncRevision
}

func (a *App) setSyncResult(status i18n.Message, err error) {
	a.syncMu.Lock()
	if err != nil {
		a.syncError = err.Error()
	} else {
		a.syncError = ""
		a.syncStatus = status
	}
	a.syncing = false
	a.syncRevision++
	a.syncMu.Unlock()
	a.refresh()
}

func (a *App) syncClient() *syncservice.Client {
	return &syncservice.Client{Token: a.Settings.SyncToken, GistID: a.Settings.SyncGistID}
}

func (a *App) beginSync() bool {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	if a.syncing {
		return false
	}
	a.syncing = true
	a.syncError = ""
	a.syncStatus = i18n.M("Syncing...")
	a.refresh()
	return true
}

// SyncUpload sends portable vault metadata to the configured gist.
func (a *App) SyncUpload() {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	if !a.beginSync() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		id, err := a.syncClient().Upload(ctx, a.portableState())
		if err == nil {
			a.update(func() {
				a.Settings.SyncGistID = id
				a.Settings.SyncUpdatedAt = time.Now().Unix()
				if a.store != nil {
					_ = a.store.SaveSyncBase(a.portableStateLocked())
					_ = a.store.SaveRevision(a.portableStateLocked())
				}
				_ = a.persist()
			})
		}
		if err != nil {
			a.setSyncResult(i18n.Message{}, err)
			return
		}
		a.setSyncResult(i18n.M("Uploaded vault metadata"), nil)
	}()
}

// SyncDownload fetches the gist and keeps local credentials.
func (a *App) SyncDownload() {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	if !a.beginSync() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		state, updated, err := a.syncClient().Download(ctx)
		if err != nil {
			a.setSyncResult(i18n.Message{}, err)
			return
		}
		base := store.State{}
		if a.store != nil {
			base, _ = a.store.LoadSyncBase()
		}
		local := a.portableState()
		if a.store != nil {
			_ = a.store.SaveRevision(local)
		}
		merged, conflicts := mergeSyncedState(base, local, state, false)
		if len(conflicts) > 0 {
			result, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  a.Window,
				Type:    mygo.MessageWarning,
				Title:   a.T("Sync conflicts"),
				Message: a.T("%d items changed on both devices.", len(conflicts)),
				Detail:  a.conflictMessage(conflicts),
				Buttons: []string{a.T("Keep local"), a.T("Use remote")},
			})
			if err != nil {
				a.setSyncResult(i18n.Message{}, err)
				return
			}
			merged, _ = mergeSyncedState(base, local, state, result.Button == 1)
		}
		a.applySyncedState(merged, updated)
	}()
}

// SyncNow downloads when the gist changed, otherwise uploads.
func (a *App) SyncNow() {
	unlock := a.lockStateIfNeeded()
	empty := a.Settings.SyncGistID == ""
	unlock()
	if empty {
		a.SyncUpload()
		return
	}
	unlock = a.lockStateIfNeeded()
	defer unlock()
	if !a.beginSync() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		state, updated, err := a.syncClient().Download(ctx)
		if err == nil && updated.Unix() > a.Settings.SyncUpdatedAt {
			a.applySyncedState(state, updated)
			return
		}
		if err != nil {
			a.setSyncResult(i18n.Message{}, err)
			return
		}
		id, err := a.syncClient().Upload(ctx, a.portableState())
		if err != nil {
			a.setSyncResult(i18n.Message{}, err)
			return
		}
		a.update(func() {
			a.Settings.SyncGistID = id
			a.Settings.SyncUpdatedAt = time.Now().Unix()
			_ = a.persist()
		})
		a.setSyncResult(i18n.M("Uploaded vault metadata"), nil)
	}()
}

func (a *App) portableState() store.State {
	if !a.inView.Load() {
		a.stateMu.Lock()
		defer a.stateMu.Unlock()
	}
	return a.portableStateLocked()
}

func (a *App) portableStateLocked() store.State {
	hosts := append([]domain.Host(nil), a.Hosts...)
	for i := range hosts {
		hosts[i].Password = ""
		hosts[i].PrivateKey = ""
		hosts[i].Passphrase = ""
		hosts[i].PassphraseMode, hosts[i].KeyEncryption = "", ""
	}
	keys := append([]domain.SSHKey(nil), a.Keys...)
	for i := range keys {
		keys[i].PrivateKey = ""
		keys[i].Passphrase = ""
		keys[i].PassphraseMode, keys[i].Encryption = "", ""
	}
	settings := a.Settings
	settings.SyncToken = ""
	settings.Language = domain.LanguageSystem
	settings.ColorScheme = ""
	settings.CustomAccent = ""
	settings.InterfaceFont, settings.TerminalFont = domain.InterfaceFontSystem, domain.TerminalFontSystem
	settings.SidebarHidden = false
	settings.FileManagerMode = ""
	settings.FilePreviewDisabled = false
	settings.TerminalOutputDisabled = false
	settings.TerminalCommandOutputDisabled = nil
	settings.TerminalEnhancementsDisabled = false
	settings.TerminalLogDisabled = false
	settings.TerminalStatusDisabled = false
	settings.TerminalTelemetry = domain.TerminalTelemetry{}
	settings.TerminalBackgrounds = domain.TerminalBackgrounds{}
	settings.Shortcuts = nil
	return store.State{
		Section:  string(a.Section),
		Hosts:    hosts,
		Settings: settings,
		Keys:     keys,
		Snippets: append([]domain.Snippet(nil), a.Snippets...),
		Known:    append([]domain.KnownHost(nil), a.Known...),
		Ports:    append([]domain.PortForward(nil), a.Ports...),
	}
}

func (a *App) applySyncedState(state store.State, updated time.Time) {
	a.update(func() {
		hostSecrets := make(map[string]domain.Host, len(a.Hosts))
		for _, host := range a.Hosts {
			hostSecrets[host.ID] = host
		}
		keySecrets := make(map[string]domain.SSHKey, len(a.Keys))
		for _, key := range a.Keys {
			keySecrets[key.ID] = key
		}
		for i := range state.Hosts {
			host := domain.NormalizeHost(state.Hosts[i])
			saved := hostSecrets[host.ID]
			host.Password, host.PrivateKey, host.Passphrase = saved.Password, saved.PrivateKey, saved.Passphrase
			host.PassphraseMode, host.KeyEncryption = saved.PassphraseMode, saved.KeyEncryption
			state.Hosts[i] = host
		}
		for i := range state.Keys {
			key := &state.Keys[i]
			saved := keySecrets[key.ID]
			key.PrivateKey, key.Passphrase = saved.PrivateKey, saved.Passphrase
			key.PassphraseMode, key.Encryption = saved.PassphraseMode, saved.Encryption
			if saved.PrivateKey != "" {
				key.PublicKey = saved.PublicKey
			}
		}
		settings := state.Settings
		settings.SyncToken = a.Settings.SyncToken
		settings.SyncGistID = a.Settings.SyncGistID
		settings.SyncUpdatedAt = updated.Unix()
		settings.Language = a.Settings.Language
		settings.ColorScheme = a.Settings.ColorScheme
		settings.CustomAccent = a.Settings.CustomAccent
		settings.InterfaceFont, settings.TerminalFont = a.Settings.InterfaceFont, a.Settings.TerminalFont
		settings.SidebarHidden = a.Settings.SidebarHidden
		settings.FileManagerMode = a.Settings.FileManagerMode
		settings.FilePreviewDisabled = a.Settings.FilePreviewDisabled
		settings.TerminalOutputDisabled = a.Settings.TerminalOutputDisabled
		settings.TerminalCommandOutputDisabled = a.Settings.TerminalCommandOutputDisabled
		settings.TerminalEnhancementsDisabled = a.Settings.TerminalEnhancementsDisabled
		settings.TerminalLogDisabled = a.Settings.TerminalLogDisabled
		settings.TerminalStatusDisabled = a.Settings.TerminalStatusDisabled
		settings.TerminalTelemetry = a.Settings.TerminalTelemetry
		settings.TerminalBackgrounds = a.Settings.TerminalBackgrounds
		settings.Shortcuts = domain.NormalizeShortcutOverrides(a.Settings.Shortcuts)
		a.Hosts = state.Hosts
		a.Keys = state.Keys
		a.Snippets = state.Snippets
		a.Known = state.Known
		a.Ports = state.Ports
		a.Settings = domain.NormalizeSettings(settings)
		a.configureTerminalHighlights()
		a.Selected = ""
		_ = a.persist()
		if a.store != nil {
			_ = a.store.SaveSyncBase(a.portableStateLocked())
			_ = a.store.SaveRevision(a.portableStateLocked())
		}
	})
	a.setSyncResult(i18n.M("Downloaded vault metadata from %s", updated.Format(time.RFC3339)), nil)
}

// StartAutoSync starts the periodic sync loop.
func (a *App) StartAutoSync() {
	if a.syncStop != nil {
		return
	}
	stop := make(chan struct{})
	a.syncStop = stop
	go func() {
		for {
			a.stateMu.Lock()
			minutes := a.Settings.SyncMinutes
			auto := a.Settings.AutoSync
			token := strings.TrimSpace(a.Settings.SyncToken)
			a.stateMu.Unlock()
			if minutes < 1 {
				minutes = 15
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Duration(minutes) * time.Minute):
				if auto && token != "" {
					a.SyncNow()
				}
			}
		}
	}()
}

// StopAutoSync stops the periodic sync loop.
func (a *App) StopAutoSync() {
	if a.syncStop == nil {
		return
	}
	close(a.syncStop)
	a.syncStop = nil
}

// SyncRevisions lists available sync snapshots.
func (a *App) SyncRevisions() []store.Revision {
	if a.store == nil {
		return nil
	}
	revisions, _ := a.store.Revisions()
	return revisions
}

// RestoreSyncRevision applies a saved snapshot while keeping local secrets.
func (a *App) RestoreSyncRevision(name string) {
	if a.store == nil {
		return
	}
	state, err := a.store.LoadRevision(name)
	if err != nil {
		a.setSyncResult(i18n.Message{}, err)
		return
	}
	a.applySyncedState(state, time.Now())
	a.setSyncResult(i18n.M("Restored revision %s", name), nil)
}
