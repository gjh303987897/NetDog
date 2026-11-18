package app

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"netcatty/internal/domain"
	"netcatty/internal/store"
)

func (a *App) chooseKeyFile() {
	// No extension filter: standard OpenSSH private key files are extensionless.
	parent, title := a.Window, a.T("Import key file")
	a.chooseKeyFileWith(func() ([]string, error) {
		return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title})
	})
}

func (a *App) chooseKeyFileWith(pick func() ([]string, error)) <-chan struct{} {
	if !a.keyEditor || a.keyImporting {
		return nil
	}
	version, draft, mobile := a.keyEditVersion, a.keyDraft, a.mobile != nil
	a.keyImporting, a.keyErr = true, ""
	done := make(chan struct{})
	go func() {
		defer close(done)
		paths, err := pick()
		var key domain.SSHKeyFile
		if err == nil && len(paths) > 0 {
			key, err = store.ReadSSHKeyFile(paths[0])
			// The phone picker copies documents to the app cache. Remove the
			// cached copy once parsed, even if the file was invalid.
			if mobile {
				_ = os.Remove(paths[0])
			}
		}
		a.update(func() {
			if !a.keyEditor || a.keyEditVersion != version {
				return
			}
			a.keyImporting = false
			if err != nil {
				// Native dialog errors may include platform internals. Key
				// parsing and file errors use stable, translated messages.
				if len(paths) == 0 {
					a.keyErr = "Could not open the key file picker."
				} else {
					a.keyErr = err.Error()
				}
				return
			}
			if len(paths) == 0 || a.keyDraft != draft {
				return
			}
			a.keyDraft.PublicKey, a.keyDraft.PrivateKey = key.PublicKey, key.PrivateKey
			a.keyDraft.Passphrase = ""
			a.keyFileName = filepath.Base(paths[0])
			if a.keyDraft.Label == "" || (a.editingKey == "" && a.keyDraft.Label == a.T("New key")) {
				a.keyDraft.Label = a.keyFileName
			}
			a.keyEncrypted = key.Encrypted
		})
	}()
	return done
}
