package app

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"netdog/internal/domain"
)

var errSSHUnlockRequired = errors.New("SSH private key needs to be unlocked.")
var errSSHKeyUnavailable = errors.New("The saved SSH identity is unavailable.")

type keyCredential struct {
	id, label, privateKey, passphrase string
	mode                              domain.PassphraseMode
}

type sshCredentialRef struct {
	host  domain.Host
	saved bool
}

type runKeyPassphrase struct {
	privateKey, passphrase string
}

type sshUnlockRequest struct {
	ctx                       context.Context
	cancel                    context.CancelFunc
	label, passphrase, status string
	input                     chan string
	id                        uint64
	submitting                bool
}

// A saved identity and a host-owned key each have an independent run cache.
func (a *App) rememberKeyForRun(id, privateKey, passphrase string) {
	if passphrase == "" {
		delete(a.runKeyPassphrases, id)
		return
	}
	if a.runKeyPassphrases == nil {
		a.runKeyPassphrases = make(map[string]runKeyPassphrase)
	}
	a.runKeyPassphrases[id] = runKeyPassphrase{privateKey, passphrase}
}

func (a *App) openKeySecret(value string) (string, error) {
	if a.store == nil {
		return value, nil
	}
	return a.store.OpenSSHSecret(value)
}

func (a *App) sealKeyPair(privateKey, passphrase *string) error {
	if a.store == nil {
		return nil
	}
	private, err := a.store.SealSSHSecret(*privateKey)
	if err != nil {
		return err
	}
	pass, err := a.store.SealSSHSecret(*passphrase)
	if err != nil {
		return err
	}
	*privateKey, *passphrase = private, pass
	return nil
}

func hostCredential(host domain.Host) keyCredential {
	return keyCredential{"host:" + host.ID, host.Label, host.PrivateKey, host.Passphrase, host.PassphraseMode}
}

func (a *App) keyCredential(host domain.Host) (keyCredential, error) {
	if host.PrivateKey != "" || host.IdentityFileID == "" {
		return hostCredential(host), nil
	}
	for _, key := range a.Keys {
		if key.ID == host.IdentityFileID {
			credential := keyCredential{"key:" + key.ID, key.DisplayName(), key.PrivateKey, key.Passphrase, key.PassphraseMode}
			// Earlier versions let hosts supply their own saved override. New keys
			// with an explicit policy control unlocking at the identity level.
			if key.PassphraseMode == "" && host.Passphrase != "" {
				credential.passphrase = host.Passphrase
			}
			return credential, nil
		}
	}
	return keyCredential{}, errSSHKeyUnavailable
}

// Only the signer resolver travels with an SSH route. On future dials it reads
// the current identity and policy, so an open tab cannot reuse a removed key
// or a remembered passphrase that the user has cleared.
func (a *App) authorizeSSHHost(host domain.Host, draft bool) domain.Host {
	if host.SSHSigner != nil || (host.PrivateKey == "" && host.IdentityFileID == "") {
		return host
	}
	ref := sshCredentialRef{host: host}
	if !draft && host.ID != "" {
		for _, saved := range a.Hosts {
			if saved.ID == host.ID {
				ref.saved = true
				ref.host = domain.Host{ID: host.ID, Hostname: host.Hostname, Port: host.Port, Username: host.Username, JumpHostID: host.JumpHostID}
				break
			}
		}
	}
	if draft && host.PrivateKey != "" && a.hostDraft.Passphrase != "" {
		// Test the passphrase already validated in this draft without storing it.
		ref.host.PassphraseMode = domain.PassphraseRemember
	}
	host.PrivateKey, host.Passphrase = "", ""
	host.SSHSigner = func(ctx context.Context, interactive bool) (ssh.Signer, error) {
		return a.readSSHSigner(ctx, ref, interactive)
	}
	return host
}

func (a *App) currentCredential(ref sshCredentialRef) (keyCredential, error) {
	if !ref.saved {
		return a.keyCredential(ref.host)
	}
	for _, host := range a.Hosts {
		if host.ID != ref.host.ID {
			continue
		}
		if !hasSSHService(host) {
			break
		}
		host.Protocol = domain.ProtocolSSH
		host = domain.NormalizeHost(host)
		if host.Hostname == ref.host.Hostname && host.Port == ref.host.Port &&
			host.Username == ref.host.Username && host.JumpHostID == ref.host.JumpHostID {
			return a.keyCredential(host)
		}
		break
	}
	return keyCredential{}, errSSHKeyUnavailable
}

func (a *App) readSSHSigner(ctx context.Context, ref sshCredentialRef, interactive bool) (ssh.Signer, error) {
	var credential keyCredential
	var cached string
	err := context.Canceled
	a.update(func() {
		if ctx.Err() != nil || a.keyUnlockClosed {
			return
		}
		credential, err = a.currentCredential(ref)
		if err == nil {
			entry := a.runKeyPassphrases[credential.id]
			if entry.privateKey == credential.privateKey {
				cached = entry.passphrase
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if credential.privateKey == "" {
		return nil, nil
	}
	private, err := a.openKeySecret(credential.privateKey)
	if err != nil {
		return nil, err
	}
	mode := domain.EffectivePassphraseMode(credential.mode, credential.passphrase)
	passphrase := ""
	switch mode {
	case domain.PassphraseRemember:
		passphrase, err = a.openKeySecret(credential.passphrase)
	case domain.PassphraseThisRun:
		passphrase = cached
	}
	if err != nil {
		return nil, err
	}
	signer, encrypted, err := domain.ParseSSHPrivateKey(private, passphrase)
	if err == nil {
		return signer, nil
	}
	if !encrypted {
		return nil, domain.ErrInvalidSSHPrivateKey
	}
	if !interactive {
		return nil, errSSHUnlockRequired
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	request := &sshUnlockRequest{ctx: ctx, cancel: cancel, label: credential.label, input: make(chan string, 1), id: a.nextSession.Add(1)}
	if passphrase != "" {
		request.status = domain.ErrKeyPassphraseInvalid.Error()
	}
	a.update(func() {
		if ctx.Err() != nil || a.keyUnlockClosed {
			cancel()
			return
		}
		a.keyUnlockQueue = append(a.keyUnlockQueue, request)
	})
	defer a.update(func() { a.removeUnlockRequest(request) })
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case entered := <-request.input:
			signer, _, err = domain.ParseSSHPrivateKey(private, entered)
			if err != nil {
				a.update(func() {
					request.status = domain.ErrKeyPassphraseInvalid.Error()
					request.submitting = false
				})
				continue
			}
			valid := false
			a.update(func() {
				current, err := a.currentCredential(ref)
				valid = ctx.Err() == nil && !a.keyUnlockClosed && err == nil && current == credential
				if valid && mode == domain.PassphraseThisRun && (ref.saved || ref.host.PrivateKey == "") {
					a.rememberKeyForRun(credential.id, credential.privateKey, entered)
				}
			})
			if !valid {
				return nil, errSSHKeyUnavailable
			}
			return signer, nil
		}
	}
}

func (a *App) removeUnlockRequest(request *sshUnlockRequest) {
	for i, item := range a.keyUnlockQueue {
		if item == request {
			item.passphrase = ""
			copy(a.keyUnlockQueue[i:], a.keyUnlockQueue[i+1:])
			a.keyUnlockQueue[len(a.keyUnlockQueue)-1] = nil
			a.keyUnlockQueue = a.keyUnlockQueue[:len(a.keyUnlockQueue)-1]
			return
		}
	}
}

func (a *App) keyUnlockView(c *ui.Context) {
	if len(a.keyUnlockQueue) == 0 {
		return
	}
	request := a.keyUnlockQueue[0]
	open := request.ctx.Err() == nil
	width, _ := c.Size()
	title := a.T("Unlock SSH key")
	ui.Modal(c.Key("ssh-key-unlock").Key(request.id), &open, func() {
		ui.Column(c).Width(360).MaxWidth(width - 40).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			ui.Text(c, request.label).SingleLine()
			ui.TextInput(c, &request.passphrase).Label(a.T("Key passphrase")).Password().AutoFocus().Disabled(request.submitting)
			if request.status != "" {
				ui.Text(c, a.T(request.status)).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).MinHeight(44).Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, a.T("Unlock")).MinHeight(44).Disabled(request.passphrase == "" || request.submitting).Clicked() {
					request.submitting = true
					request.input <- request.passphrase
					request.passphrase, request.status = "", ""
				}
			})
		})
	}).Label(title)
	if !open {
		request.cancel()
		a.removeUnlockRequest(request)
	}
}

func (a *App) passphraseModeField(c *ui.Context, mode *domain.PassphraseMode) {
	modes := []domain.PassphraseMode{domain.PassphraseAlwaysAsk, domain.PassphraseThisRun, domain.PassphraseRemember}
	labels := []string{a.T("Unlock every time"), a.T("Remember for this run"), a.T("Remember passphrase")}
	selected := labels[0]
	for i, value := range modes {
		if *mode == value {
			selected = labels[i]
			break
		}
	}
	label := a.T("Passphrase storage")
	ui.Text(c, label).FontSize(12).TextColor(c.Theme().TextMuted)
	if ui.Select(c, &selected, labels).Label(label).Changed() {
		for i, option := range labels {
			if option == selected {
				*mode = modes[i]
				break
			}
		}
	}
}
