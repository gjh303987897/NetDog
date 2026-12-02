//go:build android || ios

package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"netdog/internal/app"
	"netdog/internal/brand"
	"netdog/internal/store"
)

func main() {
	mygo.App.SetName(brand.Name)
	state := app.New()
	mygo.App.WhenReady(func() {
		options := state.MobileWindowOptions(runtime.GOOS)
		loadMobileState(state)
		state.ApplyLanguage()
		state.Window = mygo.NewWindow(options)
		state.Window.OnFocus(state.Window.Invalidate)
		state.Window.OnBlur(state.Window.Invalidate)
		state.Window.OnShow(state.Window.Invalidate)
		state.Window.OnHide(state.Window.Invalidate)
		state.Window.OnShow(func() { state.SetMonitoringWindowHidden(false) })
		state.Window.OnHide(func() { state.SetMonitoringWindowHidden(true) })
		state.ObservePrivateKeyView()
		offSuspend := mygo.Power.OnSuspend(func() {
			state.SetMonitoringSuspended(true)
			state.SetProxmoxSuspended(true)
		})
		offResume := mygo.Power.OnResume(func() {
			state.SetMonitoringSuspended(false)
			state.SetProxmoxSuspended(false)
		})
		state.Window.OnClosed(func() {
			offSuspend()
			offResume()
			state.CloseAll()
		})
		mygo.Theme.OnUpdated(state.Window.Invalidate)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func loadMobileState(state *app.App) {
	data, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Printf("Mobile data directory: %v", err)
		state.SetMobileStartupError("Could not open the vault. Changes will not be saved.")
		return
	}
	state.SetKnownHostsPath(filepath.Join(data, "known_hosts"))
	vault, err := openMobileVault(filepath.Join(data, "native"))
	if err == nil {
		err = state.AttachStore(vault)
	}
	if err != nil {
		log.Printf("Mobile vault: %v", err)
		state.SetMobileStartupError("Could not open the vault. Changes will not be saved.")
	}
}

func openMobileVault(dir string) (*store.Store, error) {
	const keyName = "vault-encryption-key"
	saved, err := mygo.Secrets.Get(keyName)
	var key [32]byte
	switch {
	case errors.Is(err, mygo.ErrSecretNotFound):
		rand.Read(key[:])
		if err := mygo.Secrets.Set(keyName, key[:]); err != nil {
			return nil, fmt.Errorf("save vault key: %w", err)
		}
	case err != nil:
		return nil, fmt.Errorf("read vault key: %w", err)
	case len(saved) != len(key):
		return nil, errors.New("invalid vault key length")
	default:
		copy(key[:], saved)
	}
	return store.OpenWithKey(dir, key)
}
