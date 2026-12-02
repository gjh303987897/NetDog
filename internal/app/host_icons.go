package app

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

type hostIconPreset struct {
	os     domain.HostOS
	label  string
	path   *ui.Path
	stroke float32
}

// Glyphs use a 24-point grid and follow the user's theme accent.
var hostIconPresets = []hostIconPreset{
	{os: "", label: "Automatic"},
	{os: domain.HostOSUnknown, label: "Generic host"},
	{os: domain.HostOSWindows, label: "Windows",
		path: ui.MustParsePath("M3 4h8v7H3z M13 4h8v7h-8z M3 13h8v7H3z M13 13h8v7h-8z")},
	{os: domain.HostOSMacOS, label: "macOS",
		path: ui.MustParsePath("M12.5 7.2c1.7-2.1 3.8-2.6 6.1-1.2-1.5 1.1-2.2 2.6-1.7 4.6.4 1.4 1.2 2.3 2.9 3-.8 2.7-2.9 6-4.8 6-1 0-1.8-.7-2.9-.7s-2 .7-3 .7c-2.4 0-5.1-4.9-5.1-8.6 0-3 1.8-5.3 4.7-5.3 1.7 0 2.6 1.5 3.8 1.5z M12.3 5.8c.2-2.6 1.7-4 4.1-4.5-.1 2.4-1.6 4.2-4.1 4.5z")},
	{os: domain.HostOSLinux, label: "Linux",
		path: ui.MustParsePath("M7 12C5.5 13.5 4 16 4 18l3-.5M17 12c1.5 1.5 3 4 3 6l-3-.5M7 12V9a5 5 0 0 1 10 0v3c1 1.3 1.4 3 1.4 4.3a6.4 4.2 0 0 1-12.8 0C5.6 15 6 13.3 7 12z M10 11l2 2 2-2-2-1z M10 8h.1M14 8h.1M8.5 20.2l-2.5 1M15.5 20.2l2.5 1"), stroke: 1.65},
	{os: domain.HostOSDebian, label: "Debian",
		path: ui.MustParsePath("M14 21C8 20 4 15.5 4.5 10.5 5 5.5 9.5 2.5 14 3.5c4.3.9 5.9 4.4 4.6 8-1 2.8-4.1 4.2-6.5 2.9-2-1.1-2-3.8-.4-5 1-.7 2.5-.4 3.2.5"), stroke: 2},
	{os: domain.HostOSProxmox, label: "Proxmox VE",
		path: ui.MustParsePath("M3 5h4l5 5 5-5h4l-7 7 7 7h-4l-5-5-5 5H3l7-7z")},
	{os: domain.HostOSUbuntu, label: "Ubuntu",
		path: ui.MustParsePath("M4.9 8.7A7.8 7.8 0 0 1 11 4.3m5.8 1.3A7.8 7.8 0 0 1 19.6 14m-4 4.9a7.8 7.8 0 0 1-9.2-1.8 M4.6 12.1a1.7 1.7 0 1 0 0 3.4 1.7 1.7 0 1 0 0-3.4 M14.1 3.1a1.7 1.7 0 1 0 0 3.4 1.7 1.7 0 1 0 0-3.4 M18.6 16.1a1.7 1.7 0 1 0 0 3.4 1.7 1.7 0 1 0 0-3.4"), stroke: 1.8},
	{os: domain.HostOSFedora, label: "Fedora",
		path: ui.MustParsePath("M7.5 12h8M9.5 18.5v-7c0-3.8 1.9-6.4 5.3-6.4 2.6 0 4.2 1.8 4.2 4.1 0 2.4-1.8 3.8-4.3 3.8H9c-2.6 0-4 1.4-4 3.5C5 18.6 6.5 20 8.6 20c2.8 0 4.5-2.1 4.5-4.7V10"), stroke: 1.9},
	{os: domain.HostOSArch, label: "Arch Linux",
		path: ui.MustParsePath("M12 2.5 3 21l5.7-2.5c0-2.9 1.4-5.1 3.3-5.1s3.3 2.2 3.3 5.1L21 21z")},
	{os: domain.HostOSAlpine, label: "Alpine Linux",
		path: ui.MustParsePath("M2.5 19.5 10 5l4.1 7.2 2-3.2 5.4 10.5z M7 11l3 2 3-2"), stroke: 1.8},
	{os: domain.HostOSRedHat, label: "Red Hat Enterprise Linux",
		path: ui.MustParsePath("M7 13.2 9 5.8c.3-.9 1.3-1.1 2.3-.3l1.4 1 1.7-1c.9-.5 1.9-.2 2.2.9l1.7 6.7c-2.8 1.6-8.1 1.9-11.3.1z M6.4 13.8C1.8 14.5 2.4 18 7 19c4.5 1.3 11.7.2 13.6-1.8 1.1-1.2.2-2.6-1.5-3-3 2.3-9.6 2.5-12.7-.4z")},
	{os: domain.HostOSOpenSUSE, label: "openSUSE",
		path: ui.MustParsePath("M3 16c0 3.3 5.2 3.2 5.2.2 0-1.9-2.5-2.4-3.3-.9m3.3.9c0-2.8 2-4.4 5-4.4-.2-3.1 1.8-5.3 4.5-5.3 2.7 0 4.3 1.8 4.3 4.4 0 2.7-2.5 4.6-6 4.6h-3.5l-1.5 2.2m7.7-7.6h-.1"), stroke: 1.9},
	{os: domain.HostOSFreeBSD, label: "FreeBSD",
		path: ui.MustParsePath("M7.6 7.7c.1-1.9-.2-3.9-1.3-5.5 2.3.7 3.6 2.3 4.3 4m5.8 1.5c-.1-1.9.2-3.9 1.3-5.5-2.3.7-3.6 2.3-4.3 4 M18.8 13.4a6.8 6.8 0 1 1-13.6 0 6.8 6.8 0 0 1 13.6 0z"), stroke: 1.9},
}

func savedHostIcon(host domain.Host) hostIconPreset {
	os := host.IconOS(runtime.GOOS)
	for _, preset := range hostIconPresets {
		if os == preset.os {
			return preset
		}
	}
	return hostIconPreset{}
}

func hostIconBadge(c *ui.Context, preset hostIconPreset) {
	t := c.Theme()
	ui.Box(c).Size(30, 30).Shrink(0).Radius(7).Center().Background(t.Accent.Alpha(0.12)).Children(func() {
		if preset.path == nil {
			ui.Icon(c, iconHosts).FontSize(16).TextColor(t.Accent).Role(ui.RoleNone)
			return
		}
		hostIconGlyph(c, preset, 20, t.Accent)
	})
}

func hostIconGlyph(c *ui.Context, preset hostIconPreset, size float32, color ui.Color) {
	ui.Box(c).Size(size, size).Role(ui.RoleNone).Draw(func(p *ui.Painter, rect ui.Rect) {
		scale := min(rect.W, rect.H) / 24
		transform := ui.Scaling(scale, scale).Then(ui.Translation(rect.X, rect.Y))
		p.Transform(transform, 0, 0, func() {
			if preset.stroke == 0 {
				p.FillPath(preset.path, color)
			} else {
				p.StrokePath(preset.path, preset.stroke, color)
			}
		})
	})
}

func (a *App) hostIconSelector(c *ui.Context) {
	value := string(domain.ParseHostOS(string(a.hostDraft.OSOverride)))
	values := make([]string, 0, len(hostIconPresets))
	labels := make([]string, 0, len(hostIconPresets))
	for _, preset := range hostIconPresets {
		values = append(values, string(preset.os))
		labels = append(labels, preset.label)
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, a.T("Host icon")).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			hostIconBadge(c, savedHostIcon(a.hostDraft))
			selector := a.selectValue(c, &value, values, labels, "Host icon").Grow(1).MinWidth(0)
			if a.mobile != nil {
				selector.MinHeight(44)
			}
			if selector.Changed() {
				a.hostDraft.OSOverride = domain.HostOS(value)
			}
		})
	})
}
