package app

import (
	"net/url"
	"strings"

	"netdog/internal/brand"
	"netdog/internal/domain"
	"netdog/internal/i18n"
)

// HandleDeepLink opens the resource named by a netdog:// URL.
func (a *App) HandleDeepLink(raw string) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != brand.Slug && parsed.Scheme != "netcatty") {
		a.setNotice(notificationError, i18n.M("Invalid link: %s", raw))
		a.refresh()
		return
	}
	target := strings.Trim(parsed.Host+parsed.Path, "/")
	switch parsed.Host {
	case "settings":
		a.Section = SectionSettings
	case "host":
		id := parsed.Query().Get("id")
		if id == "" {
			id = strings.TrimPrefix(parsed.Path, "/")
		}
		a.openLinkedHost(id, false)
	case "sftp":
		id := parsed.Query().Get("id")
		if id == "" {
			id = strings.TrimPrefix(parsed.Path, "/")
		}
		a.openLinkedHost(id, true)
	case "new":
		a.OpenLocalTerminal()
	default:
		a.setNotice(notificationError, i18n.M("Unknown link: %s", target))
	}
	a.refresh()
}

func (a *App) openLinkedHost(id string, sftp bool) {
	if id == "" {
		a.setNotice(notificationWarning, i18n.M("Link has no host ID"))
		return
	}
	for _, host := range a.Hosts {
		if host.ID != id {
			continue
		}
		a.Section = SectionHosts
		a.Selected = id
		if sftp && host.Protocol != domain.ProtocolLocal {
			a.OpenSFTP(id)
		} else {
			a.OpenHost(host)
		}
		a.setNotice(notificationSuccess, i18n.M("Opened %s", host.Label))
		return
	}
	a.setNotice(notificationError, i18n.M("Host not found: %s", id))
}
