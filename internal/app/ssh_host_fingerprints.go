package app

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh/knownhosts"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/store"
	"netdog/internal/theme"
)

const hostFingerprintsTitle = "SSH host fingerprints"

type hostFingerprintPage struct {
	returnSection Section
	query         string
	entries       []store.SSHHostKey
	err           error
	view          *fingerprintCard
	remove        *fingerprintCard
}

type fingerprintCard struct {
	store.SSHHostKey
	title, addresses string
}

func (a *App) hostFingerprintButton(c *ui.Context, height float32) {
	label := a.T(hostFingerprintsTitle)
	if connectionToolbarButton(c, iconKnownHosts, label, label, height).Clicked() {
		a.hostFingerprints = hostFingerprintPage{returnSection: a.Section}
		a.loadHostFingerprints()
		a.Section = SectionHostFingerprints
		c.Invalidate()
	}
}

func (a *App) loadHostFingerprints() {
	page := &a.hostFingerprints
	if a.knownHostsPath == "" {
		page.entries, page.err = nil, errors.New("SSH host fingerprints are unavailable.")
		return
	}
	page.entries, page.err = store.ListSSHHostKeys(a.knownHostsPath)
}

func (a *App) hostFingerprintCards() []fingerprintCard {
	labels := make(map[string]string)
	for _, host := range a.Hosts {
		if hasSSHService(host) {
			address := knownhosts.Normalize(sshEndpoint(domain.NormalizeHost(host)))
			if _, exists := labels[address]; !exists {
				labels[address] = strings.TrimSpace(host.Label)
			}
		}
	}
	page := &a.hostFingerprints
	words := strings.Fields(strings.ToLower(page.query))
	var cards []fingerprintCard
	for _, entry := range page.entries {
		addresses := strings.Join(entry.Hosts, ", ")
		title := addresses
		for _, host := range entry.Hosts {
			if label := labels[knownhosts.Normalize(host)]; label != "" {
				title = label
				break
			}
		}
		if strings.HasPrefix(addresses, "|") {
			title, addresses = a.T("Hashed host address"), ""
		}
		search := strings.ToLower(strings.Join([]string{title, addresses, entry.KeyType, entry.Fingerprint}, " "))
		if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(search, word) }) {
			continue
		}
		if title == addresses {
			addresses = ""
		}
		cards = append(cards, fingerprintCard{SSHHostKey: entry, title: title, addresses: addresses})
	}
	slices.SortStableFunc(cards, func(a, b fingerprintCard) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.title), strings.ToLower(b.title)), cmp.Compare(a.KeyType, b.KeyType), cmp.Compare(a.Fingerprint, b.Fingerprint))
	})
	return cards
}

func (a *App) hostFingerprintView(c *ui.Context, colors theme.Palette) {
	page := &a.hostFingerprints
	a.connectionListPage(c.Key("host-fingerprints-page"), colors, hostFingerprintsTitle, "Saved SSH host fingerprints", "Search fingerprints", &page.query,
		func(c *ui.Context, height float32) {
			a.connectionBackButton(c.Key("back"), height, func() {
				a.Section = page.returnSection
				a.hostFingerprints = hostFingerprintPage{}
			})
			label := a.T("Refresh")
			if connectionToolbarButton(c.Key("refresh"), iconRefresh, label, label, height).Clicked() {
				a.loadHostFingerprints()
				c.Invalidate()
			}
		}, func(c *ui.Context) {
			if page.err != nil {
				a.hostFingerprintInfo(c, iconAlert, c.Theme().Danger, a.T("Could not load SSH host fingerprints."), a.T(page.err.Error()))
				return
			}
			if !a.Settings.VerifyHostKeys {
				a.hostFingerprintInfo(c, iconAlert, c.Theme().Warning, a.T("SSH host key verification is off."), "")
			}
			cards := a.hostFingerprintCards()
			if len(cards) == 0 {
				if len(page.entries) != 0 {
					a.hostFingerprintInfo(c, iconKnownHosts, c.Theme().Accent, a.T("No matching fingerprints."), "")
				} else {
					a.hostFingerprintInfo(c, iconKnownHosts, c.Theme().Accent, a.T("No SSH host fingerprints saved."), a.T("Fingerprints appear here after you trust a server during SSH connection."))
				}
				return
			}
			connectionCards(c, cards, func(c *ui.Context, card fingerprintCard) { a.hostFingerprintCard(c, colors, card) })
		})
	if a.Section != SectionHostFingerprints {
		return
	}
	if page.view != nil {
		a.viewHostFingerprint(c, *page.view)
	} else if page.remove != nil {
		a.confirmForgetHostFingerprint(c, *page.remove)
	}
}

func (a *App) hostFingerprintInfo(c *ui.Context, icon *ui.SVG, tint ui.Color, title, detail string) {
	t := c.Theme()
	ui.Row(c).FillWidth().MaxWidth(600).MinWidth(0).Padding(12).Gap(10).Radius(10).
		Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
		hostFingerprintIcon(c, icon, tint)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(13).Bold()
			if detail != "" {
				ui.Text(c, detail).FontSize(12).MinWidth(0).TextColor(t.TextMuted)
			}
		})
	})
}

func hostFingerprintIcon(c *ui.Context, icon *ui.SVG, tint ui.Color) {
	ui.Box(c).Size(36, 36).Shrink(0).Radius(9).Center().Background(tint.Alpha(.14)).Children(func() {
		ui.Icon(c, icon).Size(19, 19).TextColor(tint).Role(ui.RoleNone)
	})
}

func (a *App) hostFingerprintCard(c *ui.Context, colors theme.Palette, card fingerprintCard) {
	t := c.Theme()
	tile := connectionCardSlot(c.Key(card.ID)).Basis(316).MaxWidth(460).Gap(10).Padding(12).Radius(11).
		Background(colors.PanelRaised).Border(1, t.Border)
	if !c.Preferences().HighContrast {
		tile.Shadow(0, 4, 12, -2, t.Text.Alpha(0.12))
	}
	tile.Children(func() {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
			hostFingerprintIcon(c, iconKnownHosts, t.Accent)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, card.title).FontSize(15).Bold().MinWidth(0)
				if card.addresses != "" {
					ui.Text(c, card.addresses).FontSize(11).MinWidth(0).TextColor(t.TextMuted)
				}
				ui.Text(c, card.KeyType).FontSize(11).MinWidth(0).TextColor(t.TextMuted)
			})
		})
		ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
			height := a.connectionToolbarHeight()
			viewLabel := a.T("View fingerprint")
			removeLabel := a.T("Remove fingerprint")
			if connectionToolbarButton(c.Key("view"), iconFile, viewLabel, viewLabel, height).Clicked() {
				a.hostFingerprints.view = &card
				c.Invalidate()
			}
			if connectionToolbarButton(c.Key("forget"), iconMinus, removeLabel, removeLabel, height).Clicked() {
				a.hostFingerprints.remove = &card
				c.Invalidate()
			}
		})
	})
}

func (a *App) viewHostFingerprint(c *ui.Context, card fingerprintCard) {
	open := true
	width, height := c.Size()
	top, right, bottom, left := c.SafeArea()
	title := a.T("View fingerprint")
	modal := ui.Modal(c.Key("view-host-fingerprint"), &open, func() {
		ui.Column(c).Width(460).MaxWidth(max(0, width-left-right-42)).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(16).Bold()
			ui.Scroll(c).FillWidth().MinHeight(0).Shrink(1).MaxHeight(max(56, min(300, height-top-bottom-186))).Children(func() {
				ui.Column(c).FillWidth().MinWidth(0).Gap(10).Children(func() {
					ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
						hostFingerprintIcon(c, iconKnownHosts, c.Theme().Accent)
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Text(c, card.title).Bold().MinWidth(0)
							if card.addresses != "" {
								ui.Text(c, card.addresses).FontSize(12).MinWidth(0).TextColor(c.Theme().TextMuted)
							}
						})
					})
					hostFingerprintValue(c, card.SSHHostKey)
				})
			})
			ui.Row(c).FillWidth().Wrap().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Close")).MinHeight(44).Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, a.T("Copy fingerprint")).MinHeight(44).Clicked() && open {
					c.WriteClipboard(card.Fingerprint)
					a.setNotice(notificationSuccess, i18n.M("Fingerprint copied"))
				}
			})
		})
	}).Label(title)
	confirmationIntro(c, modal)
	if !open {
		a.hostFingerprints.view = nil
		c.Invalidate()
	}
}

func hostFingerprintValue(c *ui.Context, entry store.SSHHostKey) {
	t := c.Theme()
	ui.Column(c).FillWidth().MinWidth(0).Gap(3).Padding(8, 9).Radius(7).Background(t.SurfacePressed.Mix(t.Surface, 0.35)).Children(func() {
		ui.Text(c, entry.KeyType).FontSize(11).Bold().TextColor(t.TextMuted).MinWidth(0)
		ui.Text(c, entry.Fingerprint).Font("monospace").FontSize(11).Selectable().FillWidth().MinWidth(0)
	})
}

func (a *App) confirmForgetHostFingerprint(c *ui.Context, card fingerprintCard) {
	open := true
	width, height := c.Size()
	top, right, bottom, left := c.SafeArea()
	title := a.T("Remove trust for this SSH key?")
	modal := ui.Modal(c.Key("forget-host-fingerprint"), &open, func() {
		ui.Column(c).Width(460).MaxWidth(max(0, width-left-right-42)).Gap(10).Children(func() {
			ui.Text(c, title).FontSize(16).Bold()
			ui.Scroll(c).FillWidth().MinHeight(0).Shrink(1).MaxHeight(max(56, min(300, height-top-bottom-186))).Children(func() {
				ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
					ui.Text(c, card.title).Bold()
					if card.addresses != "" {
						ui.Text(c, card.addresses).FontSize(12).TextColor(c.Theme().TextMuted)
					}
					hostFingerprintValue(c, card.SSHHostKey)
					ui.Text(c, a.T("Future connections may ask you to verify the server key again.")).FontSize(12).TextColor(c.Theme().TextMuted)
					if len(card.Hosts) > 1 {
						ui.Text(c, a.T("This record applies to all listed addresses.")).FontSize(12).TextColor(c.Theme().TextMuted)
					}
				})
			})
			ui.Row(c).FillWidth().Wrap().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).MinHeight(44).Clicked() {
					open = false
				}
				if ui.Button(c, a.T("Remove trust")).MinHeight(44).TextColor(c.Theme().Danger).Clicked() && open {
					err := store.ForgetSSHHostKey(a.knownHostsPath, card.ID)
					switch {
					case errors.Is(err, store.ErrSSHHostKeyMissing):
						a.setNotice(notificationWarning, i18n.M("This SSH host fingerprint is no longer saved."))
					case err != nil:
						a.setNotice(notificationError, i18n.M("Could not remove SSH host fingerprint: %s", err.Error()))
					default:
						a.setNotice(notificationSuccess, i18n.M("SSH host fingerprint removed."))
					}
					a.loadHostFingerprints()
					open = false
				}
			})
		})
	}).Label(title)
	confirmationIntro(c, modal)
	if !open {
		a.hostFingerprints.remove = nil
		c.Invalidate()
	}
}
