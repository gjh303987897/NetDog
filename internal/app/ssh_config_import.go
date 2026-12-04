package app

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/store"
)

type sshConfigImport struct {
	busy   bool
	source string
	err    i18n.Message
	rows   []sshConfigImportRow
}

type sshConfigImportRow struct {
	entry    domain.SSHConfigEntry
	selected bool
}

func (a *App) loadSSHConfig(dialog *sshConfigImport, pick func() ([]string, error)) <-chan struct{} {
	dialog.busy, dialog.err = true, i18n.Message{}
	mobile := a.mobile != nil
	done := make(chan struct{})
	go func() {
		defer close(done)
		paths, err := pick()
		var report i18n.Message
		var source string
		var rows []sshConfigImportRow
		if err != nil {
			report = i18n.M("Could not open the SSH config file picker.")
		} else if len(paths) > 0 {
			filename := paths[0]
			source = filepath.Base(filename)
			var home, login string
			if !mobile {
				home, _ = os.UserHomeDir()
				if current, err := user.Current(); err == nil {
					login = current.Username
					if _, account, ok := strings.Cut(login, `\`); ok {
						login = account
					}
				}
			}
			entries, err := store.ReadSSHConfig(filename, home, login, !mobile)
			if mobile {
				_ = os.Remove(filename) // MyGo returns the app's temporary copy.
			}
			var syntax *store.SSHConfigSyntaxError
			switch {
			case errors.As(err, &syntax):
				report = i18n.M("Invalid SSH config syntax in %s at line %d.", syntax.File, syntax.Line)
			case err != nil:
				report = i18n.M(err.Error())
			default:
				rows = make([]sshConfigImportRow, 0, len(entries))
				for _, entry := range entries {
					rows = append(rows, sshConfigImportRow{entry: entry, selected: entry.Issue == ""})
				}
			}
		}
		a.update(func() {
			if a.sshConfigImport != dialog {
				return
			}
			dialog.busy, dialog.err = false, report
			if source != "" {
				dialog.source, dialog.rows = source, rows
			}
		})
	}()
	return done
}

func (a *App) confirmSSHConfig(dialog *sshConfigImport) {
	var selected []domain.SSHConfigEntry
	for _, row := range dialog.rows {
		if row.selected {
			selected = append(selected, row.entry)
		}
	}
	if len(selected) == 0 {
		return
	}
	if a.store == nil {
		dialog.err = i18n.M("The vault is unavailable.")
		return
	}
	hosts, added := domain.MergeSSHConfig(a.Hosts, selected)
	if added > 0 {
		before := a.Hosts
		for i := range hosts {
			if hosts[i].PrivateKey == "" || hosts[i].KeyEncryption != "" {
				continue
			}
			_, encrypted, inspectErr := domain.ParseSSHPrivateKey(hosts[i].PrivateKey, "")
			if inspectErr == nil || encrypted {
				hosts[i].KeyEncryption = domain.PrivateKeyEncryption(encrypted)
			}
			if err := a.sealKeyPair(&hosts[i].PrivateKey, &hosts[i].Passphrase); err != nil {
				dialog.err = i18n.M("Could not save imported SSH hosts.")
				return
			}
		}
		a.Hosts = hosts
		if err := a.persist(); err != nil {
			a.Hosts = before
			dialog.err = i18n.M("Could not save imported SSH hosts.")
			return
		}
		a.setNotice(notificationSuccess, i18n.M("Added SSH hosts: %d", added))
	} else {
		a.setNotice(notificationInfo, i18n.M("The selected SSH hosts are already saved."))
	}
	a.Query = ""
	a.sshConfigImport = nil
}

func (a *App) sshConfigImportButton(c *ui.Context) {
	label := a.T("Import SSH config")
	if connectionToolbarButton(c, iconFile, label, label, a.connectionToolbarHeight()).Clicked() {
		a.sshConfigImport = &sshConfigImport{}
		c.Invalidate()
	}
}

func (a *App) sshConfigImportView(c *ui.Context) {
	dialog := a.sshConfigImport
	if dialog == nil {
		return
	}
	open := true
	title := a.T("Import SSH config")
	width, height := c.Size()
	buttonHeight := float32(32)
	if a.mobile != nil {
		buttonHeight = 44
	}
	ui.Modal(c.Key("ssh-config-import"), &open, func() {
		ui.Column(c).Width(max(140, min(width-48, 560))).MaxHeight(max(200, height-60)).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			if a.mobile == nil && ui.Button(c, a.T("Read ~/.ssh/config")).FillWidth().Height(buttonHeight).Disabled(dialog.busy).Clicked() && open {
				a.loadSSHConfig(dialog, func() ([]string, error) {
					home, err := os.UserHomeDir()
					if err != nil {
						return nil, err
					}
					return []string{filepath.Join(home, ".ssh", "config")}, nil
				})
			}
			if ui.Button(c, a.T("Choose SSH config file")).FillWidth().Height(buttonHeight).Disabled(dialog.busy).Clicked() && open {
				parent, label := a.Window, a.T("Choose SSH config file")
				a.loadSSHConfig(dialog, func() ([]string, error) {
					return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: label, ShowHiddenFiles: true})
				})
			}
			if dialog.busy {
				ui.Text(c, a.T("Reading SSH config…")).FontSize(12)
			}
			if !dialog.err.Empty() {
				ui.Text(c, dialog.err.Text(a.Locale())).FontSize(12).TextColor(c.Theme().Danger)
			}
			if dialog.rows != nil && len(dialog.rows) == 0 {
				ui.Text(c, a.T("No named SSH hosts were found in %s.", dialog.source)).FontSize(12)
			}
			selected := 0
			if len(dialog.rows) != 0 {
				ui.Text(c, dialog.source).SingleLine().Bold().FontSize(12)
				ui.Text(c, a.T("Selected hosts and their jump hosts are added to the vault. Configure credentials in NetDog.")).FontSize(12)
				ui.Scroll(c.Key("ssh-config-hosts")).MaxHeight(max(70, min(height-298, 320))).MinHeight(0).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(8).Children(func() {
						for i := range dialog.rows {
							row := &dialog.rows[i]
							a.sshConfigImportEntry(c.Key(row.entry.Alias), row, buttonHeight)
							if row.selected {
								selected++
							}
						}
					})
				})
			}
			ui.Row(c).Gap(8).FillWidth().Children(func() {
				if ui.Button(c, a.T("Cancel")).Grow(1).MinWidth(0).Height(buttonHeight).Clicked() {
					a.sshConfigImport = nil
				}
				if ui.PrimaryButton(c, a.T("Import selected")).Grow(1).MinWidth(0).Height(buttonHeight).
					Disabled(dialog.busy || selected == 0).Clicked() && open {
					a.confirmSSHConfig(dialog)
				}
			})
		})
	}).Label(title)
	if !open {
		a.sshConfigImport = nil
	}
}

func (a *App) sshConfigImportEntry(c *ui.Context, row *sshConfigImportRow, height float32) {
	e := row.entry
	ui.Column(c).Gap(3).FillWidth().Children(func() {
		if e.Issue != "" {
			ui.Text(c, e.Alias).Bold().SingleLine()
			ui.Text(c, a.T(e.Issue)).FontSize(12).TextColor(c.Theme().Danger)
			return
		}
		ui.Checkbox(c, &row.selected, e.Alias).MinHeight(height)
		addresses := make([]string, 0, len(e.Route))
		for _, hop := range e.Route {
			addresses = append(addresses, hop.Host.Address())
		}
		ui.Text(c, strings.Join(addresses, " → ")).FontSize(12).TextColor(c.Theme().TextMuted)
		for _, hop := range e.Route {
			for _, file := range hop.IdentityFiles {
				ui.Text(c, a.T("Identity file for %s: %s", hop.Host.Label, file)).FontSize(12).TextColor(c.Theme().TextMuted)
			}
		}
	})
}
