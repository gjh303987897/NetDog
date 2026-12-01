package app

import (
	"context"
	"testing"
	"time"

	"netdog/internal/deviceauth"
	"netdog/internal/domain"
	"netdog/internal/store"
	"netdog/internal/testutil/keytest"
)

func TestPrivateKeyViewGuardsVaultRead(t *testing.T) {
	fixture := keytest.New(t)
	vault, err := store.OpenWithKey(t.TempDir(), [32]byte{1})
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := vault.SealSSHSecret(fixture.Encrypted)
	if err != nil || sealed == fixture.Encrypted {
		t.Fatalf("could not seal the test key: %v", err)
	}
	a := New()
	a.store = vault
	a.Keys = []domain.SSHKey{{ID: "first", PrivateKey: sealed}, {ID: "second", PrivateKey: sealed}}
	t.Cleanup(a.closePrivateKeyView)
	now := time.Now()
	begin := func() *privateKeyView {
		a.closePrivateKeyView()
		_, cancel := context.WithCancel(t.Context())
		req := &privateKeyView{keyID: "first", sealed: sealed, cancel: cancel}
		a.privateKeyView = req
		return req
	}

	t.Run("pending or failed authentication", func(t *testing.T) {
		req := begin()
		a.preparePrivateKeyView(true, now)
		if req.body != nil {
			t.Fatal("pending authentication exposed the key")
		}
		a.finishPrivateKeyVerification(req, deviceauth.ErrNotVerified, now)
		a.preparePrivateKeyView(true, now)
		if req.body != nil || req.status == "" {
			t.Fatal("failed verification must leave the key hidden and give feedback")
		}
	})

	t.Run("background, foreground and automatic hide", func(t *testing.T) {
		req := begin()
		a.finishPrivateKeyVerification(req, nil, now)
		a.preparePrivateKeyView(false, now)
		if req.body != nil {
			t.Fatal("verification exposed a key while the app was inactive")
		}
		a.preparePrivateKeyView(true, now)
		if string(req.body) != fixture.Encrypted {
			t.Fatal("the viewer did not preserve the original passphrase-protected key format")
		}
		a.preparePrivateKeyView(false, now)
		if a.privateKeyView != nil || req.body != nil {
			t.Fatal("going inactive must discard the revealed key")
		}
		req = begin()
		a.finishPrivateKeyVerification(req, nil, now)
		a.preparePrivateKeyView(true, now)
		a.preparePrivateKeyView(true, now.Add(privateKeyViewTimeout))
		if a.privateKeyView != nil || req.body != nil {
			t.Fatal("the viewer exposed the key after the display deadline")
		}
	})

	t.Run("stale verification and changed key", func(t *testing.T) {
		cancelled := begin()
		req := begin()
		a.finishPrivateKeyVerification(cancelled, nil, now)
		a.preparePrivateKeyView(true, now)
		if req.body != nil {
			t.Fatal("verification of a cancelled request authorized a new request")
		}
		a.Keys[0].PrivateKey = "replaced"
		a.finishPrivateKeyVerification(req, nil, now)
		a.preparePrivateKeyView(true, now)
		if a.privateKeyView != nil || req.body != nil {
			t.Fatal("verification exposed a key different from the one selected")
		}
	})
}
