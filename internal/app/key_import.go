package app

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"netdog/internal/domain"
	"netdog/internal/store"
)

func (a *App) chooseKeyFile() {
	// No extension filter: standard OpenSSH private key files are extensionless.
	parent, title := a.Window, a.T("Import key file")
	a.chooseKeyFileWith(func() ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, ShowHiddenFiles: true})
	})
}

func (a *App) chooseKeyFileWith(pick func() ([]string, error)) <-chan struct{} {
	if !a.keyEditor || a.keyImporting {
		return nil
	}
	version, draft, mobile, replacing := a.keyEditVersion, a.keyDraft, a.mobile != nil, a.keyReplacing
	a.keyImporting, a.keyErr = true, ""
	done := make(chan struct{})
	go func() {
		defer close(done)
		key, name, err := readChosenSSHKey(pick, mobile)
		if err == nil && name != "" && replacing && key.PrivateKey == "" {
			err = domain.ErrInvalidSSHPrivateKey
		}
		a.update(func() {
			if !a.keyEditor || a.keyEditVersion != version {
				return
			}
			a.keyImporting = false
			if err != nil {
				a.keyErr = err.Error()
				return
			}
			if name == "" || a.keyDraft != draft {
				return
			}
			a.keyDraft.PublicKey, a.keyDraft.PrivateKey = key.PublicKey, key.PrivateKey
			a.keyDraft.Passphrase = ""
			a.keyFileName = name
			if a.keyDraft.Label == "" || (a.editingKey == "" && a.keyDraft.Label == a.T("New key")) {
				a.keyDraft.Label = a.keyFileName
			}
			a.keyEncrypted = key.Encrypted
			if a.editingKey != "" {
				a.keyReplacing = true
				a.keyDraft.PassphraseMode = domain.PassphraseAlwaysAsk
			}
		})
	}()
	return done
}

func readChosenSSHKey(pick func() ([]string, error), mobile bool) (domain.SSHKeyFile, string, error) {
	paths, err := pick()
	if err != nil {
		return domain.SSHKeyFile{}, "", errors.New("Could not open the key file picker.")
	}
	if len(paths) == 0 {
		return domain.SSHKeyFile{}, "", nil
	}
	path := paths[0]
	if mobile {
		// The picker hands the app a temporary copy of the selected document.
		defer os.Remove(path)
	}
	key, err := store.ReadSSHKeyFile(path)
	return key, filepath.Base(path), err
}
