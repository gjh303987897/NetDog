package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/theme"
)

func (a *App) pluginsPage(c *ui.Context, colors theme.Palette) {
	ui.Column(c).Fill().Background(colors.Panel).Children(func() {
		a.pageHeader(c, "Plugins", "Manage installed extensions and their permissions.", "Install package", a.ChoosePluginPackage)
		if a.Plugins == nil {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, "Plugin runtime is not attached").TextColor(c.Theme().TextMuted)
			})
			return
		}
		all := a.Plugins.List()
		enabled := 0
		visible := make([]domain.Plugin, 0, len(all))
		for _, p := range all {
			if p.Enabled {
				enabled++
			}
			if !p.Matches(a.pluginQuery) || (a.pluginFilter == 1 && !p.Enabled) || (a.pluginFilter == 2 && p.Enabled) {
				continue
			}
			visible = append(visible, p)
		}
		ui.Column(c).FillWidth().Padding(12, 18).Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconSearch).FontSize(15).TextColor(c.Theme().TextMuted)
				ui.TextInput(c, &a.pluginQuery).Label("Search plugins").Placeholder("Search plugins").Grow(1)
				ui.Segmented(c, &a.pluginFilter, "All", "Enabled", "Disabled")
				if ui.Button(c, "Reload plugins").Disabled(a.pluginBusy).Clicked() {
					a.ReloadPlugins()
				}
			})
			ui.Row(c).Gap(12).Children(func() {
				ui.Text(c, fmt.Sprintf("%d installed · %d enabled · %d disabled", len(all), enabled, len(all)-enabled)).FontSize(12).TextColor(c.Theme().TextMuted)
				if a.pluginBusy {
					ui.Text(c, "Working…").FontSize(12).TextColor(c.Theme().TextMuted)
				}
			})
		})
		ui.Divider(c).Background(c.Theme().Border)
		ui.Scroll(c).Grow(1).Padding(16).Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				if a.pluginError != "" {
					ui.Text(c, a.pluginError).TextColor(c.Theme().Danger)
				}
				if a.pluginNotice != "" {
					ui.Text(c, a.pluginNotice).FontSize(12).TextColor(c.Theme().TextMuted)
				}
				if p := a.pluginCandidate; p != nil {
					a.pluginInstallPreview(c, *p)
				}
				if len(all) == 0 {
					ui.Column(c).FillWidth().Padding(40).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconPlug).FontSize(28).TextColor(c.Theme().Accent)
						ui.Text(c, "No plugins installed").Bold()
						ui.Text(c, "Install a .netcatty-plugin package to add a WASM extension.").FontSize(12).TextColor(c.Theme().TextMuted)
					})
					return
				}
				if len(visible) == 0 {
					ui.Column(c).FillWidth().Padding(40).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "No matching plugins").Bold()
						ui.Text(c, "Try another search or show all installed plugins.").FontSize(12).TextColor(c.Theme().TextMuted)
						if ui.Button(c, "Clear filters").Clicked() {
							a.pluginQuery, a.pluginFilter = "", 0
						}
					})
					return
				}
				for _, p := range visible {
					a.pluginRow(c.Key("plugin-"+p.ID), p)
				}
			})
		})
	})
}

func (a *App) pluginInstallPreview(c *ui.Context, p domain.Plugin) {
	ui.Column(c).FillWidth().Padding(16).Gap(8).Radius(6).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, "Install "+p.DisplayName()+"?").Bold()
		details := []string{p.ID}
		if p.Version != "" {
			details = append(details, "v"+p.Version)
		}
		if p.Author != "" {
			details = append(details, p.Author)
		}
		ui.Text(c, strings.Join(details, " · ")).FontSize(12)
		if p.Description != "" {
			ui.Text(c, p.Description).FontSize(12)
		}
		ui.Text(c, "The plugin will be installed disabled. Permissions require your approval.").FontSize(12)
		ui.Text(c, "The checksum verifies package integrity, not the publisher's identity.").FontSize(11).TextColor(c.Theme().TextMuted)
		for _, permission := range p.Permissions {
			ui.Text(c, "Requests: "+pluginPermissionDescription(permission)).FontSize(12)
		}
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c, "Confirm install").Disabled(a.pluginBusy).Clicked() {
				a.InstallPluginPackage()
			}
			if ui.Button(c, "Cancel install").Disabled(a.pluginBusy).Clicked() {
				a.pluginCandidate, a.pluginInstallPath = nil, ""
			}
		})
	})
}

func (a *App) pluginRow(c *ui.Context, p domain.Plugin) {
	state := a.Plugins.State(p.ID)
	starting := state == "starting"
	ui.Column(c).FillWidth().Radius(6).Background(c.Theme().Surface).Children(func() {
		ui.Row(c).FillWidth().Padding(12).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(34, 34).Radius(8).Background(c.Theme().SurfaceHover).Center().Children(func() {
				ui.Icon(c, iconPlug).FontSize(18).TextColor(c.Theme().Accent)
			})
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				ui.Text(c, p.DisplayName()).Bold().SingleLine()
				detail := p.ID
				if p.Version != "" {
					detail += " · v" + p.Version
				}
				ui.Text(c, detail).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
			})
			kind := "WASM"
			if p.RuntimeKind() == domain.PluginRuntimeProcess {
				kind = "Local process"
			}
			ui.Badge(c, kind)
			statusColor := c.Theme().TextMuted
			if state == "running" {
				statusColor = c.Theme().Success
			} else if state == "error" {
				statusColor = c.Theme().Danger
			}
			ui.Text(c, strings.ToUpper(state[:1])+state[1:]).FontSize(11).TextColor(statusColor)
			enabled, label := p.Enabled, "Enable "+p.DisplayName()
			if enabled {
				label = "Disable " + p.DisplayName()
			}
			ui.Column(c).Gap(3).AlignItems(ui.Center).Children(func() {
				if ui.Switch(c, &enabled).Label(label).Disabled(starting || a.pluginBusy).Changed() {
					a.EnablePlugin(p.ID, enabled)
				}
				text := "Disabled"
				if p.Enabled {
					text = "Enabled"
				}
				ui.Text(c, text).FontSize(10).TextColor(c.Theme().TextMuted)
			})
			detailsLabel := "Details"
			if a.pluginDetailsID == p.ID {
				detailsLabel = "Hide details"
			}
			if ui.Button(c, detailsLabel).Label("Details for " + p.DisplayName()).Clicked() {
				if a.pluginDetailsID == p.ID {
					a.pluginDetailsID = ""
				} else {
					a.pluginDetailsID = p.ID
				}
			}
			if ui.ButtonBase(c).Label("Delete "+p.DisplayName()).Tooltip("Delete plugin").Size(26, 26).Radius(6).Disabled(a.pluginBusy || starting).Children(func() {
				ui.Icon(c, iconClose).FontSize(11).TextColor(c.Theme().Danger)
			}).Clicked() {
				a.pluginRemoveID = p.ID
			}
		})
		if a.pluginRemoveID == p.ID {
			ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
				ui.Text(c, "Delete "+p.DisplayName()+"?").Bold()
				ui.Text(c, "Remove this plugin and revoke its permissions? Private data will be retained.").FontSize(12)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "Confirm delete").Disabled(a.pluginBusy || starting).Clicked() {
						a.UninstallPlugin(p.ID)
					}
					if ui.Button(c, "Cancel delete").Disabled(a.pluginBusy).Clicked() {
						a.pluginRemoveID = ""
					}
				})
			})
		}
		if a.pluginDetailsID == p.ID {
			ui.Divider(c).Background(c.Theme().Border)
			a.pluginDetails(c, p, state)
		}
	})
}

func (a *App) pluginDetails(c *ui.Context, p domain.Plugin, state string) {
	starting := state == "starting"
	ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
		if p.Description != "" {
			ui.Text(c, p.Description).FontSize(12)
		}
		if p.RuntimeKind() == domain.PluginRuntimeWASM {
			details := "WASM · API v" + strconv.Itoa(p.APIVersion)
			if p.Author != "" {
				details += " · " + p.Author
			}
			ui.Text(c, details).FontSize(11).TextColor(c.Theme().TextMuted)
			if len(p.Permissions) > 0 {
				ui.Text(c, "Permissions").FontSize(12).Bold()
			}
			grants := a.Plugins.Grants(p.ID)
			for _, permission := range p.Permissions {
				allow := slices.Contains(grants, permission)
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Switch(c, &allow).Label("Allow " + permission + " for " + p.DisplayName()).Disabled(starting || a.pluginBusy).Changed() {
						a.GrantPluginPermission(p.ID, permission, allow)
					}
					ui.Column(c).Gap(2).Grow(1).Children(func() {
						ui.Text(c, "Allow "+permission).FontSize(12)
						ui.Text(c, pluginPermissionDescription(permission)).FontSize(11).TextColor(c.Theme().TextMuted)
					})
				})
			}
		} else {
			ui.Text(c, "Trusted local process · runs with your system account's permissions").FontSize(11).TextColor(c.Theme().TextMuted)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if state == "running" || starting {
				if ui.Button(c, "Stop").Label("Stop " + p.DisplayName()).Disabled(a.pluginBusy).Clicked() {
					a.StopPlugin(p.ID)
				}
				canView := p.RuntimeKind() == domain.PluginRuntimeProcess || slices.Contains(p.Permissions, domain.PluginPermissionUI)
				if canView && ui.Button(c, "Refresh view").Disabled(starting || a.pluginBusy).Clicked() {
					a.RefreshPluginView(p.ID)
				}
			} else {
				approved := true
				grants := a.Plugins.Grants(p.ID)
				for _, permission := range p.Permissions {
					approved = approved && slices.Contains(grants, permission)
				}
				if ui.Button(c, "Start").Label("Start " + p.DisplayName()).Disabled(!p.Enabled || !approved || a.pluginBusy).Clicked() {
					a.StartPlugin(p.ID)
				}
				hint := "Enabled plugins start only when you click Start."
				if !p.Enabled {
					hint = "Enable this plugin to start it."
				} else if !approved {
					hint = "Approve the requested permissions before starting."
				}
				ui.Text(c, hint).FontSize(11).TextColor(c.Theme().TextMuted)
			}
		})
		if view := a.PluginView(p.ID); view != nil {
			ui.Divider(c).Background(c.Theme().Border)
			if view.Error != "" {
				ui.Text(c, view.Error).FontSize(11).TextColor(c.Theme().Danger)
			} else {
				a.pluginViewNode(c, p.ID, view.Root, 0)
			}
		}
		if logs := a.Plugins.Logs(p.ID); len(logs) > 0 {
			ui.Text(c, "Recent activity").FontSize(12).Bold()
			for _, line := range logs {
				ui.Text(c, line).Font("monospace").FontSize(10).TextColor(c.Theme().TextMuted).SingleLine()
			}
		}
	})
}
