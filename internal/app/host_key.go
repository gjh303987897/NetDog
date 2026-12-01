package app

import (
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

type hostKeyEditor struct {
	original           domain.Host
	preserveClearedKey bool
	fileName           string
	importing          bool
	err                error
	inspectedKey       string
	encrypted          bool
	rejectedPassphrase bool
}

func (a *App) chooseHostKeyFile() {
	parent, title := a.Window, a.T("Choose private key file")
	a.chooseHostKeyFileWith(func() ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, ShowHiddenFiles: true})
	})
}

func (a *App) chooseHostKeyFileWith(pick func() ([]string, error)) <-chan struct{} {
	editor := a.hostKey
	if editor == nil || editor.importing {
		return nil
	}
	draft, mobile := a.hostDraft, a.mobile != nil
	editor.importing, editor.err = true, nil
	done := make(chan struct{})
	go func() {
		defer close(done)
		key, name, err := readChosenSSHKey(pick, mobile)
		if errors.Is(err, domain.ErrInvalidSSHKey) || (err == nil && name != "" && key.PrivateKey == "") {
			err = domain.ErrInvalidSSHPrivateKey
		}
		a.update(func() {
			if a.hostKey != editor {
				return
			}
			editor.importing = false
			if !sameHostKey(a.hostDraft, draft) {
				return
			}
			if err != nil {
				editor.err = err
			} else if name != "" {
				a.setHostKey("", key.PrivateKey, name)
			}
		})
	}()
	return done
}

// Switch between a keychain reference and a key owned by this host.
func (a *App) setHostKey(identity, privateKey, fileName string) {
	a.hostDraft.IdentityFileID = identity
	a.hostDraft.PrivateKey = privateKey
	a.hostDraft.Passphrase = ""
	a.hostDraft.KeyEncryption = ""
	a.hostDraft.PassphraseMode = domain.PassphraseAlwaysAsk
	a.hostKey.preserveClearedKey = false
	a.hostKey.fileName = fileName
	a.hostKey.err = nil
	a.hostKey.rejectedPassphrase = false
	a.hostTestStatus = i18n.Message{}
}

// Reattach sealed fields only when the editor kept the original identity.
func (a *App) hostDraftWithSavedKey() domain.Host {
	host := a.hostDraft
	if editor := a.hostKey; editor != nil && editor.preserveClearedKey && host.IdentityFileID == editor.original.IdentityFileID && host.PrivateKey == "" {
		host.PrivateKey = editor.original.PrivateKey
		if host.Passphrase == "" && domain.EffectivePassphraseMode(host.PassphraseMode, editor.original.Passphrase) == domain.PassphraseRemember {
			host.Passphrase = editor.original.Passphrase
		}
	}
	return host
}

func (a *App) validateHostKey(host *domain.Host) error {
	if !hasSSHService(*host) {
		return nil
	}
	credential, err := a.keyCredential(*host)
	if err != nil {
		return err
	}
	if credential.privateKey == "" {
		return nil
	}
	if host.PrivateKey != "" && a.hostKey != nil && host.PrivateKey == a.hostKey.original.PrivateKey &&
		(host.Passphrase == a.hostKey.original.Passphrase || host.Passphrase == "") {
		if host.KeyEncryption == domain.KeyEncrypted && host.PassphraseMode == domain.PassphraseRemember && host.Passphrase == "" {
			return domain.ErrKeyPassphraseRequired
		}
		return nil
	}
	if host.PrivateKey == "" {
		return nil
	} // A managed identity unlocks at connection time.
	private, err := a.openKeySecret(credential.privateKey)
	if err != nil {
		return err
	}
	pass, err := a.openKeySecret(credential.passphrase)
	if err != nil {
		return err
	}
	_, encrypted, err := domain.ParseSSHPrivateKey(private, pass)
	if err == nil {
		if host.PrivateKey != "" {
			host.KeyEncryption = domain.PrivateKeyEncryption(encrypted)
			if !encrypted {
				host.Passphrase = ""
			}
		}
		return nil
	}
	if !encrypted {
		return domain.ErrInvalidSSHPrivateKey
	}
	if a.hostKey != nil {
		a.hostKey.rejectedPassphrase = true
	}
	return err
}

func sameHostKey(first, second domain.Host) bool {
	return first.IdentityFileID == second.IdentityFileID && first.PrivateKey == second.PrivateKey &&
		first.Passphrase == second.Passphrase && first.PassphraseMode == second.PassphraseMode
}

func (a *App) hostKeyUnchanged(draft domain.Host) bool {
	return a.hostKey != nil && a.editingHost != "" && sameHostKey(a.hostKey.original, draft)
}

func (a *App) hostKeyNeedsPassphrase() bool {
	editor := a.hostKey
	if editor == nil {
		return false
	}
	if a.hostDraft.PrivateKey != "" {
		if editor.inspectedKey != a.hostDraft.PrivateKey {
			editor.inspectedKey = a.hostDraft.PrivateKey
			_, editor.encrypted, _ = domain.ParseSSHPrivateKey(a.hostDraft.PrivateKey, "")
		}
		return editor.encrypted
	}
	if editor.preserveClearedKey && editor.original.PrivateKey != "" {
		return a.hostDraft.KeyEncryption == domain.KeyEncrypted && a.hostDraft.PassphraseMode == domain.PassphraseRemember && editor.original.Passphrase == ""
	}

	return false
}

func (a *App) hostIdentitySelector(c *ui.Context) {
	ui.Column(c).Children(func() {
		ui.Text(c, a.T("Keychain identity")).FontSize(12).TextColor(c.Theme().TextMuted)
		none := a.T("None")
		options, ids := []string{none}, []string{""}
		counts := map[string]int{none: 1}
		for _, key := range a.Keys {
			counts[key.DisplayName()]++
		}
		selected := none
		for _, key := range a.Keys {
			label := key.DisplayName()
			if counts[label] > 1 {
				label += " [" + key.ID + "]"
			}
			options, ids = append(options, label), append(ids, key.ID)
			if key.ID == a.hostDraft.IdentityFileID {
				selected = label
			}
		}
		if selected == none && a.hostDraft.IdentityFileID != "" {
			selected = a.T("Unavailable keychain identity") + " [" + a.hostDraft.IdentityFileID + "]"
			options, ids = append(options, selected), append(ids, a.hostDraft.IdentityFileID)
		}
		if ui.Select(c, &selected, options).Label(a.T("Keychain identity")).Changed() {
			for i, option := range options {
				if selected == option && ids[i] != a.hostDraft.IdentityFileID {
					a.setHostKey(ids[i], "", "")
					break
				}
			}
		}
	})
}

func (a *App) hostPrivateKeyFields(c *ui.Context) {
	editor := a.hostKey
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Private key")).Grow(1).FontSize(12).TextColor(c.Theme().TextMuted)
			button := ui.Button(c, a.T("Choose private key file")).Disabled(editor.importing)
			if a.mobile != nil {
				button.MinHeight(44)
			}
			if button.Clicked() {
				a.chooseHostKeyFile()
			}
		})
		if editor.preserveClearedKey && editor.original.PrivateKey != "" && a.hostDraft.PrivateKey == "" {
			ui.Text(c, a.T("A private key is saved for this host.")).FontSize(12).TextColor(c.Theme().TextMuted)
			if ui.Button(c, a.T("Remove private key")).Clicked() {
				a.setHostKey("", "", "")
			}
		}
		if editor.fileName != "" {
			ui.Text(c, editor.fileName).SingleLine().FontSize(11).TextColor(c.Theme().TextMuted)
		}
		if editor.fileName == "" && ui.TextArea(c, &a.hostDraft.PrivateKey).Label(a.T("Private key")).Lines(4, 10).Font("monospace").Changed() {
			a.setHostKey("", a.hostDraft.PrivateKey, "")
		}
	})
	if a.hostDraft.PrivateKey != "" && a.hostKeyNeedsPassphrase() ||
		editor.preserveClearedKey && editor.original.PrivateKey != "" && a.hostDraft.KeyEncryption == domain.KeyEncrypted {
		pass := ""
		if editor.preserveClearedKey && a.hostDraft.PrivateKey == "" {
			pass = editor.original.Passphrase
		}
		mode := domain.EffectivePassphraseMode(a.hostDraft.PassphraseMode, pass)
		before := mode
		a.passphraseModeField(c, &mode)
		if before != mode {
			a.hostDraft.PassphraseMode = mode
			a.hostDraft.Passphrase = ""
		}
	}
	if a.hostKeyNeedsPassphrase() {
		ui.Column(c).Children(func() {
			ui.Text(c, a.T("Key passphrase")).FontSize(12).TextColor(c.Theme().TextMuted)
			ui.TextInput(c, &a.hostDraft.Passphrase).Label(a.T("Key passphrase")).Password().OnChange(func() {
				editor.err = nil
				a.hostTestStatus = i18n.Message{}
			})
			if a.hostDraft.Passphrase == "" && editor.err == nil && a.hostTestStatus.Empty() {
				ui.Text(c, a.T(domain.ErrKeyPassphraseRequired.Error())).FontSize(12).TextColor(c.Theme().TextMuted)
			}
		})
	}
}
