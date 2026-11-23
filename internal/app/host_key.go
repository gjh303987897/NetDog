package app

import (
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

type hostKeyEditor struct {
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
	a.hostKey.fileName = fileName
	a.hostKey.err = nil
	a.hostKey.rejectedPassphrase = false
	a.hostTestStatus = i18n.Message{}
}

func (a *App) validateHostKey(host domain.Host) error {
	if !hasSSHService(host) {
		return nil
	}
	resolved := a.resolveHostCredentials(host)
	if resolved.PrivateKey == "" {
		return nil
	}
	_, encrypted, err := domain.ParseSSHPrivateKey(resolved.PrivateKey, resolved.Passphrase)
	if err == nil {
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
	return first.IdentityFileID == second.IdentityFileID &&
		first.PrivateKey == second.PrivateKey && first.Passphrase == second.Passphrase
}

func (a *App) hostKeyUnchanged(draft domain.Host) bool {
	for _, saved := range a.Hosts {
		if a.editingHost != "" && saved.ID == a.editingHost {
			return sameHostKey(saved, draft)
		}
	}
	return false
}

func (a *App) hostKeyNeedsPassphrase() bool {
	probe := a.hostDraft
	probe.Passphrase = "" // Check for a keychain passphrase without the host's override.
	probe = a.resolveHostCredentials(probe)
	editor := a.hostKey
	if editor.inspectedKey != probe.PrivateKey {
		editor.inspectedKey = probe.PrivateKey
		// Detect encryption without attempting to unlock the key each frame.
		_, editor.encrypted, _ = domain.ParseSSHPrivateKey(probe.PrivateKey, "")
	}
	return editor.encrypted && (probe.Passphrase == "" || editor.rejectedPassphrase)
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
		if editor.fileName != "" {
			ui.Text(c, editor.fileName).SingleLine().FontSize(11).TextColor(c.Theme().TextMuted)
		}
		if ui.TextArea(c, &a.hostDraft.PrivateKey).Label(a.T("Private key")).Lines(4, 10).Font("monospace").Changed() {
			a.setHostKey("", a.hostDraft.PrivateKey, "")
		}
	})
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
