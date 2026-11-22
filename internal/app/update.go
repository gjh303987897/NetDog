package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"

	"netdog/internal/i18n"
)

// AppVersion returns the running build version.
func (a *App) AppVersion() string {
	return mygo.App.Version()
}

// UpdateStatus returns the last update check result.
func (a *App) UpdateStatus() string {
	a.updateMu.Lock()
	defer a.updateMu.Unlock()
	return a.updateStatus.Text(a.Locale())
}

// UpdateAvailable reports whether a checked update can be installed.
func (a *App) UpdateAvailable() bool {
	a.updateMu.Lock()
	defer a.updateMu.Unlock()
	return a.pendingUpdate != nil
}

// CheckForUpdates asks the signed update feed.
func (a *App) CheckForUpdates() {
	a.updateMu.Lock()
	a.updateStatus = i18n.M("Checking...")
	a.updateMu.Unlock()
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		update, err := mygo.Updater.Check(ctx)
		a.updateMu.Lock()
		defer a.updateMu.Unlock()
		switch {
		case errors.Is(err, mygo.ErrUpdatesDisabled):
			a.updateStatus = i18n.M("Updates are unavailable in this build.")
			a.pendingUpdate = nil
		case err != nil:
			a.updateStatus = i18n.M(err.Error())
			a.pendingUpdate = nil
		case update == nil:
			a.updateStatus = i18n.M("Up to date")
			a.pendingUpdate = nil
		default:
			a.pendingUpdate = update
			a.updateStatus = i18n.M("Version %s is available", update.Version)
		}
		a.refresh()
	}()
}

// InstallUpdate downloads and installs the checked update, then relaunches.
func (a *App) InstallUpdate() {
	a.updateMu.Lock()
	update := a.pendingUpdate
	if update == nil {
		a.updateMu.Unlock()
		return
	}
	a.updateStatus = i18n.M("Downloading update...")
	a.updateMu.Unlock()
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := update.Install(ctx, nil); err != nil {
			a.updateMu.Lock()
			a.updateStatus = i18n.M(err.Error())
			a.updateMu.Unlock()
			a.refresh()
			return
		}
		a.updateMu.Lock()
		a.updateStatus = i18n.M("Restarting...")
		a.updateMu.Unlock()
		a.refresh()
		mygo.App.Relaunch()
	}()
}
