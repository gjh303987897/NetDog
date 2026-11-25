package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
	"netdog/internal/transport/proxmox"
)

func (a *App) proxmoxView(c *ui.Context, mobile bool) {
	a.loadProxmoxConnections()
	workspace := &a.proxmox
	ui.Column(c.Key("proxmox-workspace")).Fill().MinHeight(0).MinWidth(0).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if mobile && workspace.draft == nil &&
				ui.Button(c, a.T("Back")).Height(44).Clicked() {
				a.showMobilePage(mobileHosts)
			}
			ui.Text(c, a.T("Proxmox VE")).Bold().FontSize(20).Grow(1).MinWidth(0).SingleLine()
		})
		ui.Divider(c)
		if !workspace.notice.Empty() {
			ui.Text(c, workspace.notice.Text(a.Locale())).Padding(8, 12).TextColor(c.Theme().Danger)
		}
		if workspace.draft != nil {
			a.proxmoxEditor(c, workspace.draft)
		} else {
			a.proxmoxConnectionsView(c)
		}
	})
}

func (a *App) proxmoxTab(c *ui.Context, session *proxmoxSession) {
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, session.config.Name).Bold().FontSize(20).Grow(1).MinWidth(0).SingleLine()
			if ui.Button(c, a.T("Disconnect")).Height(44).Clicked() {
				a.CloseSession(session.id)
				c.Invalidate()
			}
		})
		ui.Divider(c)
		if a.proxmox.sessions[session.id] != session {
			return
		}
		switch {
		case session.client != nil:
			a.proxmoxSessionView(c, session)
		case !session.notice.Empty():
			ui.Text(c, session.notice.Text(a.Locale())).Padding(8, 12).TextColor(c.Theme().Danger)
		default:
			ui.Text(c, a.T("Connecting to Proxmox…")).Padding(12)
		}
	})
}

func (a *App) proxmoxConnectionsView(c *ui.Context) {
	workspace := &a.proxmox
	if workspace.loadError != nil {
		ui.Text(c, a.T("Could not load saved Proxmox connections.")).TextColor(c.Theme().Danger).Padding(12)
		return
	}
	ui.Scroll(c).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(12).Gap(10).Children(func() {
			if ui.PrimaryButton(c, a.T("Add Proxmox connection")).Height(44).Clicked() {
				workspace.draft = &domain.ProxmoxConnection{}
				workspace.notice, workspace.deleteID = i18n.Message{}, ""
			}
			if len(workspace.connections) == 0 {
				ui.Text(c, a.T("No Proxmox connections saved.")).TextColor(c.Theme().TextMuted)
			}
			for _, connection := range workspace.connections {
				ui.Column(c.Key(connection.ID)).FillWidth().Padding(12).Gap(6).
					Background(c.Theme().Surface).Radius(8).Children(func() {
					ui.Text(c, connection.Name).Bold().SingleLine()
					ui.Text(c, connection.Endpoint).SingleLine().TextColor(c.Theme().TextMuted)
					ui.Row(c).Wrap().FillWidth().Gap(6).Children(func() {
						if workspace.deleteID == connection.ID {
							if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
								workspace.deleteID = ""
							}
							if ui.Button(c, a.T("Confirm deletion")).Height(44).Clicked() {
								updated := slices.DeleteFunc(slices.Clone(workspace.connections), func(saved domain.ProxmoxConnection) bool {
									return saved.ID == connection.ID
								})
								if a.saveProxmoxConnections(updated) {
									workspace.deleteID = ""
								}
							}
							return
						}
						if ui.PrimaryButton(c, a.T("Connect")).Height(44).Clicked() {
							a.connectProxmox(connection)
							c.Invalidate()
						}
						if ui.Button(c, a.T("Edit")).Height(44).Clicked() {
							workspace.draft, workspace.notice, workspace.deleteID = &connection, i18n.Message{}, ""
						}
						if ui.Button(c, a.T("Delete")).Height(44).Clicked() {
							workspace.deleteID = connection.ID
						}
					})
				})
			}
		})
	})
}

func (a *App) proxmoxEditor(c *ui.Context, draft *domain.ProxmoxConnection) {
	workspace := &a.proxmox
	ui.Scroll(c.Key("proxmox-editor")).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(600).Padding(12).Gap(10).Children(func() {
			field := func(value *string, label, hint string, secret bool) {
				ui.Column(c.Key(label)).FillWidth().Gap(4).Children(func() {
					ui.Text(c, a.T(label)).FontSize(12)
					input := ui.TextInput(c, value).Label(a.T(label)).Placeholder(hint).
						FillWidth().MinWidth(0).Height(44)
					if secret {
						input.Password()
					}
				})
			}
			field(&draft.Name, "Name", "", false)
			field(&draft.Endpoint, "Proxmox HTTPS address", "https://pve.example.com:8006", false)
			field(&draft.TokenID, "Proxmox API token ID", "user@pve!netdog", false)
			field(&draft.TokenSecret, "Proxmox API token secret", "", true)
			ui.Text(c, a.T("Use a token with the PVEAuditor role.")).FontSize(12).TextColor(c.Theme().TextMuted)
			a.proxmoxHostPicker(c.Key("jump"), "Jump host", "Direct connection", draft.JumpHostID, func(id string) {
				draft.JumpHostID = id
			})
			a.proxmoxHostPicker(c.Key("node-host"), "Saved node SSH host", "None", draft.NodeHostID, func(id string) {
				draft.NodeHostID = id
			})
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				if ui.Button(c, a.T("Import Proxmox CA certificate")).Height(44).Disabled(workspace.picking).Clicked() {
					a.chooseProxmoxCA()
				}
				if draft.CA != "" && ui.Button(c, a.T("Remove CA certificate")).Height(44).Disabled(workspace.picking).Clicked() {
					draft.CA = ""
				}
			})
			if draft.CA != "" {
				ui.Text(c, a.T("Custom CA certificate loaded.")).FontSize(12).TextColor(c.Theme().TextMuted)
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
					workspace.draft, workspace.notice, workspace.picking = nil, i18n.Message{}, false
				}
				if ui.PrimaryButton(c, a.T("Save")).Height(44).Disabled(workspace.picking).Clicked() && workspace.draft != nil {
					a.saveProxmoxDraft()
				}
			})
		})
	})
}

func (a *App) proxmoxHostPicker(c *ui.Context, label, empty, selected string, choose func(string)) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, a.T(label)).FontSize(12)
		current := a.T(empty)
		if selected != "" {
			current = a.T("Saved SSH host unavailable")
			if host, found := a.savedSSHHost(selected); found {
				current = host.Label + " · " + host.Address()
			}
		}
		ui.PopoverMenuButton(c, current, func(m *ui.Menu) {
			if m.Item(a.T(empty)).Radio(selected == "").Chosen() {
				choose("")
			}
			for _, host := range a.Hosts {
				if host.Protocol != domain.ProtocolSSH {
					continue
				}
				text := host.Label + " · " + host.Address()
				if m.Item(text).Radio(selected == host.ID).Chosen() {
					choose(host.ID)
				}
			}
		}).Label(a.T(label)).FillWidth().MinWidth(0).Height(44).Justify(ui.SpaceBetween)
	})
}

func (a *App) proxmoxSessionView(c *ui.Context, session *proxmoxSession) {
	if !session.notice.Empty() {
		ui.Text(c, session.notice.Text(a.Locale())).Padding(8, 12).TextColor(c.Theme().Danger)
	}
	if session.request != nil {
		ui.Row(c).Padding(4, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.T("Loading Proxmox data…")).Grow(1).TextColor(c.Theme().TextMuted)
			if ui.Button(c, a.T("Cancel request")).Height(40).Clicked() {
				session.request.cancel()
			}
		})
	}
	switch {
	case session.logTask != nil:
		a.proxmoxLogView(c, session)
	case session.showTasks:
		a.proxmoxTasksView(c, session)
	default:
		if resource, ok := session.selectedResource(); ok {
			a.proxmoxResourceView(c, session, resource)
		} else {
			a.proxmoxInventoryView(c, session)
		}
	}
}

func (a *App) proxmoxInventoryView(c *ui.Context, session *proxmoxSession) {
	ui.Column(c.Key("proxmox-inventory")).Fill().MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Wrap().Padding(8, 12).Gap(6).Children(func() {
			for _, tab := range []struct{ id, label string }{
				{"guests", "VMs and containers"}, {"node", "Nodes"}, {"storage", "Storage"},
			} {
				button := ui.Button(c.Key(tab.id), a.T(tab.label)).Height(44)
				if tab.id == session.category {
					button.Background(c.Theme().SurfacePressed)
				}
				if button.Clicked() {
					session.category, session.listPage = tab.id, 0
				}
			}
			if ui.Button(c, a.T("Recent tasks")).Height(44).Clicked() {
				session.tasks = nil
				a.loadProxmoxTasks(session)
			}
			if ui.Button(c, a.T("Refresh")).Height(44).Disabled(session.request != nil).Clicked() {
				a.refreshProxmoxInventory(session)
			}
			if ui.Button(c, a.T("Open Proxmox in browser")).Height(44).Clicked() {
				a.openProxmoxBrowser(c, session, session.config.Endpoint)
			}
		})
		ui.Row(c).Padding(0, 12, 6, 12).Children(func() {
			ui.TextInput(c, &session.query).Placeholder(a.T("Search Proxmox resources")).
				Label(a.T("Search Proxmox resources")).FillWidth().Height(44).
				OnChange(func() { session.listPage = 0 })
		})
		const pageSize = 60
		items := filterProxmoxResources(session.resources, session.category, session.query)
		session.listPage = min(session.listPage, max(0, (len(items)-1)/pageSize))
		start := session.listPage * pageSize
		end := min(start+pageSize, len(items))
		ui.Scroll(c.Key(session.listPage)).Fill().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(0, 12, 12, 12).Gap(6).Children(func() {
				if len(items) == 0 {
					ui.Text(c, a.T("No Proxmox resources match.")).TextColor(c.Theme().TextMuted).PaddingY(8)
				}
				for _, item := range items[start:end] {
					key := proxmoxResourceKey(item)
					name := a.proxmoxResourceTitle(item)
					if ui.ButtonBase(c.Key(key)).Label(name).FillWidth().MinHeight(54).Padding(8, 10).Radius(8).
						Justify(ui.Start).Background(c.Theme().Surface).Children(func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, name).Bold().SingleLine()
								ui.Text(c, a.proxmoxResourceSubtitle(item)).TextColor(c.Theme().TextMuted).FontSize(12).SingleLine()
							})
							ui.Text(c, a.proxmoxStatus(item.Status)).FontSize(12).TextColor(proxmoxStatusColor(c, item.Status)).SingleLine()
						})
					}).Clicked() {
						session.selected, session.notice = key, i18n.Message{}
					}
				}
			})
		})
		if len(items) > pageSize {
			ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, a.T("Previous")).Height(44).Disabled(start == 0).Clicked() {
					session.listPage--
				}
				ui.Text(c, fmt.Sprintf("%d–%d / %d", start+1, end, len(items))).Grow(1).TextColor(c.Theme().TextMuted)
				if ui.Button(c, a.T("Next")).Height(44).Disabled(end == len(items)).Clicked() {
					session.listPage++
				}
			})
		}
	})
}

func filterProxmoxResources(resources []proxmox.Resource, category, query string) []proxmox.Resource {
	query = strings.ToLower(strings.TrimSpace(query))
	var items []proxmox.Resource
	for _, resource := range resources {
		if category == "guests" && resource.GuestKey() == "" || category != "guests" && resource.Type != category {
			continue
		}
		if query == "" || strings.Contains(strings.ToLower(resource.Label()+" "+resource.Node+" "+resource.ID+" "+resource.GuestKey()), query) {
			items = append(items, resource)
		}
	}
	return items
}

func (a *App) proxmoxResourceView(c *ui.Context, session *proxmoxSession, resource proxmox.Resource) {
	ui.Scroll(c.Key(proxmoxResourceKey(resource))).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(720).Padding(12).Gap(10).Children(func() {
			ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
				if ui.Button(c, a.T("Back to Proxmox resources")).Height(44).Clicked() {
					session.selected, session.notice = "", i18n.Message{}
				}
				if ui.Button(c, a.T("Refresh")).Height(44).Disabled(session.request != nil).Clicked() {
					a.refreshProxmoxInventory(session)
				}
				if resource.Type != "storage" && ui.Button(c, a.T("Recent tasks")).Height(44).Clicked() {
					session.tasks = nil
					a.loadProxmoxTasks(session)
				}
			})
			ui.Text(c, a.proxmoxResourceTitle(resource)).Bold().FontSize(22)
			ui.Text(c, a.proxmoxResourceSubtitle(resource)).TextColor(c.Theme().TextMuted)
			ui.Text(c, a.proxmoxStatus(resource.Status)).TextColor(proxmoxStatusColor(c, resource.Status)).Bold()
			a.proxmoxMetrics(c, resource)
			if guestKey := resource.GuestKey(); guestKey != "" {
				linked := session.config.GuestHosts[guestKey]
				a.proxmoxHostPicker(c.Key("guest-host"), "Guest SSH host", "None", linked, func(id string) {
					a.linkProxmoxGuest(session, guestKey, id)
				})
				ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
					if host, ok := a.savedSSHHost(linked); ok {
						a.proxmoxSSHButtons(c, host)
					}
					if resource.Type == "qemu" && ui.Button(c, a.T("Open native console")).Height(44).Clicked() {
						a.openPVEConsole(session.config, resource)
					}
					if ui.Button(c, a.T("Open console in browser")).Height(44).Clicked() {
						link, err := proxmox.ConsoleURL(session.config.Endpoint, resource)
						if err != nil {
							session.notice = proxmoxNotice(err)
						} else {
							a.openProxmoxBrowser(c, session, link)
						}
					}
				})
				if session.config.JumpHostID != "" {
					ui.Text(c, a.T("The browser needs access to the Proxmox address and its own login.")).
						FontSize(12).TextColor(c.Theme().TextMuted)
				}
			} else if resource.Type == "node" {
				if host, ok := a.savedSSHHost(session.config.NodeHostID); ok && proxmoxNodeMatchesHost(resource.Node, host) {
					ui.Row(c).Wrap().Gap(8).Children(func() { a.proxmoxSSHButtons(c, host) })
				}
			}
		})
	})
}

func proxmoxNodeMatchesHost(node string, host domain.Host) bool {
	short, _, _ := strings.Cut(host.Hostname, ".")
	return strings.EqualFold(node, short) || strings.EqualFold(node, host.Hostname)
}

func (a *App) proxmoxSSHButtons(c *ui.Context, host domain.Host) {
	if ui.PrimaryButton(c, a.T("Open SSH")).Height(44).Clicked() {
		a.openProxmoxSSH(host, false)
	}
	if ui.Button(c, a.T("Open SFTP")).Height(44).Clicked() {
		a.openProxmoxSSH(host, true)
	}
}

func (a *App) openProxmoxBrowser(c *ui.Context, session *proxmoxSession, address string) {
	c.OpenURLThen(address, func(err error) {
		if err != nil {
			a.update(func() {
				if a.proxmox.sessions[session.id] == session {
					session.notice = i18n.M("Could not open Proxmox in the browser.")
				}
			})
		}
	})
}

func (a *App) proxmoxResourceTitle(resource proxmox.Resource) string {
	if resource.GuestKey() == "" {
		return resource.Label()
	}
	if resource.Name == "" {
		return strconv.Itoa(resource.VMID)
	}
	return fmt.Sprintf("%d · %s", resource.VMID, resource.Name)
}

func (a *App) proxmoxResourceSubtitle(resource proxmox.Resource) string {
	switch resource.Type {
	case "qemu":
		return a.T("QEMU virtual machine") + " · " + resource.Node
	case "lxc":
		return a.T("LXC container") + " · " + resource.Node
	case "storage":
		return a.T("Storage") + " · " + resource.Node
	default:
		return a.T("Proxmox node")
	}
}

func (a *App) proxmoxMetrics(c *ui.Context, resource proxmox.Resource) {
	ui.Row(c).Wrap().FillWidth().Gap(8).Children(func() {
		metric := func(label, value string) {
			ui.Column(c.Key(label)).Grow(1).MinWidth(116).Padding(10).Gap(4).
				Radius(8).Background(c.Theme().Surface).Children(func() {
				ui.Text(c, a.T(label)).FontSize(12).TextColor(c.Theme().TextMuted)
				ui.Text(c, value).Bold()
			})
		}
		usage := func(used, total *int64) string {
			if used == nil && total == nil {
				return a.T("Unavailable")
			}
			if used == nil {
				return formatBytes(*total)
			}
			if total == nil {
				return formatBytes(*used)
			}
			return formatBytes(*used) + " / " + formatBytes(*total)
		}
		if resource.Type != "storage" {
			cpu := a.T("Unavailable")
			if resource.CPU != nil {
				cpu = fmt.Sprintf("%.1f%%", *resource.CPU*100)
			}
			if resource.MaxCPU != nil {
				cores := a.T("%s CPU cores", strconv.FormatFloat(*resource.MaxCPU, 'f', -1, 64))
				if resource.CPU != nil {
					cpu += " · " + cores
				} else {
					cpu = cores
				}
			}
			metric("CPU", cpu)
			metric("Memory", usage(resource.Memory, resource.MaxMem))
			if resource.GuestKey() != "" {
				metric("Root disk size", usage(nil, resource.MaxDisk))
			}
		}
		if resource.Type == "storage" {
			metric("Storage usage", usage(resource.Disk, resource.MaxDisk))
			if resource.Disk != nil && resource.MaxDisk != nil {
				metric("Free storage", formatBytes(max(0, *resource.MaxDisk-*resource.Disk)))
			}
		}
	})
}

func (a *App) proxmoxStatus(status string) string {
	switch strings.ToLower(status) {
	case "ok":
		return a.T("Completed")
	case "running":
		return a.T("Running")
	case "stopped":
		return a.T("Stopped")
	case "online":
		return a.T("Online")
	case "offline":
		return a.T("Offline")
	case "available":
		return a.T("Available")
	case "", "unknown", "unavailable":
		return a.T("Unavailable")
	default:
		return status
	}
}

func proxmoxStatusColor(c *ui.Context, status string) ui.Color {
	switch strings.ToLower(status) {
	case "ok", "running", "online", "available":
		return c.Theme().Success
	case "offline", "failed", "error":
		return c.Theme().Danger
	default:
		return c.Theme().TextMuted
	}
}

func (a *App) proxmoxTasksView(c *ui.Context, session *proxmoxSession) {
	ui.Row(c).FillWidth().Wrap().Padding(8, 12).Gap(8).Children(func() {
		if ui.Button(c, a.T("Back to Proxmox resources")).Height(44).Clicked() {
			session.cancelRequest()
			session.showTasks, session.notice = false, i18n.Message{}
		}
		if ui.Button(c, a.T("Refresh")).Height(44).Disabled(session.request != nil).Clicked() {
			a.loadProxmoxTasks(session)
		}
	})
	ui.Scroll(c.Key("proxmox-tasks")).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
			ui.Text(c, a.T("Recent tasks")).FontSize(18).Bold()
			if resource, ok := session.selectedResource(); ok {
				ui.Text(c, a.proxmoxResourceTitle(resource)).TextColor(c.Theme().TextMuted)
			}
			if len(session.tasks) == 0 && session.request == nil && session.notice.Empty() {
				ui.Text(c, a.T("No recent Proxmox tasks are visible to this token.")).TextColor(c.Theme().TextMuted)
			}
			for _, task := range session.tasks {
				title := task.Type
				if task.GuestID != "" {
					title += " · " + task.GuestID
				}
				if ui.ButtonBase(c.Key(task.UPID)).Label(a.T("View task log for %s", title)).FillWidth().MinHeight(62).
					Radius(8).Padding(8, 10).Justify(ui.Start).Background(c.Theme().Surface).Children(func() {
					ui.Column(c).FillWidth().MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, title).Bold().SingleLine()
						detail := task.Node
						if task.StartTime > 0 {
							detail += " · " + time.Unix(task.StartTime, 0).Local().Format("2006-01-02 15:04")
						}
						ui.Text(c, detail).SingleLine().FontSize(12).TextColor(c.Theme().TextMuted)
						status := task.Status
						if status == "" && task.EndTime == 0 {
							status = "running"
						}
						color := proxmoxStatusColor(c, status)
						if task.EndTime > 0 && status != "" && status != "OK" && !strings.HasPrefix(status, "WARNINGS") {
							color = c.Theme().Danger
						}
						ui.Text(c, a.proxmoxStatus(status)).SingleLine().FontSize(12).TextColor(color)
					})
				}).Clicked() {
					a.loadProxmoxLog(session, task, 0)
				}
			}
		})
	})
}

func (a *App) proxmoxLogView(c *ui.Context, session *proxmoxSession) {
	task := *session.logTask
	ui.Row(c).FillWidth().Wrap().Padding(8, 12).Gap(6).Children(func() {
		if ui.Button(c, a.T("Back to tasks")).Height(44).Clicked() {
			session.cancelRequest()
			session.logTask, session.notice = nil, i18n.Message{}
		}
		if ui.Button(c, a.T("Refresh")).Height(44).Disabled(session.request != nil).Clicked() {
			a.loadProxmoxLog(session, task, session.logOffset)
		}
		if ui.Button(c, a.T("Previous")).Height(44).Disabled(session.logOffset == 0 || session.request != nil).Clicked() {
			a.loadProxmoxLog(session, task, max(0, session.logOffset-proxmox.LogPageSize))
		}
		if ui.Button(c, a.T("Next")).Height(44).Disabled(!session.log.More || session.request != nil).Clicked() {
			a.loadProxmoxLog(session, task, session.logOffset+proxmox.LogPageSize)
		}
	})
	ui.Scroll(c.Key(session.logOffset)).Fill().MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(12).Gap(4).Children(func() {
			ui.Text(c, a.T("Proxmox task log")).Bold().FontSize(18)
			ui.Text(c, task.Node+" · "+task.Type).TextColor(c.Theme().TextMuted)
			if len(session.log.Lines) == 0 && session.request == nil && session.notice.Empty() {
				ui.Text(c, a.T("This Proxmox task log is empty.")).TextColor(c.Theme().TextMuted)
			}
			for index, line := range session.log.Lines {
				ui.Row(c.Key(index)).FillWidth().Gap(8).Children(func() {
					ui.Text(c, strconv.Itoa(line.Number)).Width(50).FontSize(12).TextColor(c.Theme().TextMuted)
					ui.Text(c, line.Text).Grow(1).MinWidth(0).FontSize(12).Selectable()
				})
			}
		})
	})
}
