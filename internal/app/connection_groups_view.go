package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
)

type connectionGroup[T any] struct {
	key, name string
	items     []T
}

func bucketConnections[T any](values []T, nameOf func(T) string) []connectionGroup[T] {
	var groups []connectionGroup[T]
	positions := make(map[string]int)
	for _, value := range values {
		name := nameOf(value)
		key := domain.ConnectionGroupKey(name)
		index, exists := positions[key]
		if !exists {
			index = len(groups)
			positions[key] = index
			groups = append(groups, connectionGroup[T]{key: key, name: name})
		}
		groups[index].items = append(groups[index].items, value)
	}
	slices.SortFunc(groups, func(a, b connectionGroup[T]) int {
		if a.key == "" && b.key != "" {
			return 1
		}
		if b.key == "" && a.key != "" {
			return -1
		}
		return strings.Compare(a.key, b.key)
	})
	return groups
}

func drawGroupedConnections[T any](a *App, c *ui.Context, values []T, searching bool, nameOf func(T) string, layout func(*ui.Context, []T, func(*ui.Context, T)), draw func(*ui.Context, T)) {
	groups := bucketConnections(values, nameOf)
	for _, group := range groups {
		groupContext := c.Key("group").Key(group.key)
		ui.Column(groupContext).FillWidth().MinWidth(0).Gap(5).Children(func() {
			if group.key != "" {
				expanded, progress := a.connectionGroupHeading(groupContext, group.key, group.name, searching)
				disclosureBody(groupContext.Key("contents"), expanded, progress, func() {
					layout(groupContext, group.items, draw)
				})
				return
			} else if len(groups) > 1 {
				ui.Text(groupContext, a.T("Ungrouped")).FontSize(14).FontWeight(600).TextColor(c.Theme().TextMuted).Padding(4, 2)
			}
			layout(groupContext, group.items, draw)
		})
	}
}

func connectionRows[T any](c *ui.Context, items []T, draw func(*ui.Context, T)) {
	for _, item := range items {
		draw(c, item)
	}
}

func (a *App) connectionGroupHeading(c *ui.Context, key, name string, searching bool) (bool, float32) {
	temporarilyOpen := a.groupMove.group == key && c.Now().Sub(a.groupMove.started) < groupMoveRevealDuration
	if temporarilyOpen {
		c.After(groupMoveRevealDuration - c.Now().Sub(a.groupMove.started))
	}
	expanded := searching || temporarilyOpen || !a.connectionGroups.Collapsed[key]
	height := float32(32)
	if a.mobile != nil {
		height = 44
	}
	header := ui.Row(c).FillWidth().MinWidth(0).Gap(4).AlignItems(ui.Center)
	progress := disclosureProgress(c, header, expanded, searching || temporarilyOpen, disclosureDuration)
	header.Children(func() {
		if ui.ButtonBase(c.Key("toggle")).Label(name).Expanded(expanded).Disabled(searching).
			Grow(1).MinWidth(0).Height(height).Padding(0, 6).Radius(6).Justify(ui.Start).KeepFocus().Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				disclosureArrow(c, progress)
				ui.Text(c, name).FontSize(14).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			})
		}).Clicked() {
			a.groupMove.group = ""
			a.groupNotice = a.persistConnectionGroups(a.connectionGroups.WithCollapsed(key, expanded))
			if a.groupNotice.Empty() {
				expanded = !expanded
			}
			c.Invalidate()
		}
		connectionActionsButton(c.Key("actions"), a.T("Actions for group %s", name), height, func(menu *ui.Menu) {
			if menu.Item(a.T("Rename group…")).Chosen() {
				a.connectionGroupAdmin = &connectionGroupManagement{source: key, name: name}
			}
			if menu.Item(a.T("Disband group…")).Chosen() {
				a.connectionGroupAdmin = &connectionGroupManagement{source: key, name: name, disband: true}
			}
		})
	})
	return expanded, progress
}

func connectionGroupTitle(section Section) string {
	if section == SectionKnownHosts || section == SectionDatabase {
		return "Edit groups…"
	}
	return "Group connections…"
}

func (a *App) connectionGroupButton(c *ui.Context, section Section, ref domain.ConnectionRef) {
	label := connectionGroupTitle(section)
	if ref.ID != "" {
		label = "Change group…"
	}
	text := a.T(label)
	if connectionToolbarButton(c, iconFolderClosed, text, text, a.connectionToolbarHeight()).Clicked() {
		a.openConnectionGroupDialog(section, ref)
		c.Invalidate()
	}
}

func (a *App) connectionGroupDialogView(c *ui.Context) {
	dialog := a.connectionGroupEdit
	if dialog == nil {
		return
	}
	catalog := a.connectionCatalog()
	open := true
	width, height := c.Size()
	title := a.T(connectionGroupTitle(dialog.section))
	if len(dialog.pending) != 0 {
		title = a.T("Confirm group changes")
	}
	modal := ui.Modal(c.Key("connection-groups"), &open, func() {
		ui.Column(c).Width(max(160, min(width-48, 560))).MaxHeight(max(200, height-60)).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(20).Bold()
			if a.store == nil || a.connectionGroupError != nil {
				ui.Text(c, a.T("Connection groups are unavailable.")).TextColor(c.Theme().Danger)
			} else {
				step := ui.Column(c.Key("group-step")).FillWidth().Gap(8)
				contentMotionFor(c, step, len(dialog.pending) != 0, true, ui.Pose{Y: 6, Fade: .2}, confirmationDuration)
				step.Children(func() {
					if len(dialog.pending) != 0 {
						a.connectionGroupConfirmation(c, dialog, catalog, height)
						return
					}
					ui.Scroll(c.Key("group-form")).FillWidth().MaxHeight(max(72, min(height-190, 520))).MinHeight(0).Children(func() {
						a.connectionGroupFields(c, dialog, catalog)
					})
					ui.Text(c, a.T("Selected connections: %d", len(dialog.selected))).FontSize(12).TextColor(c.Theme().TextMuted)
				})
			}
			if !dialog.err.Empty() {
				ui.Text(c, dialog.err.Text(a.Locale())).FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Wrap().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
					a.connectionGroupEdit = nil
				}
				if a.store == nil || a.connectionGroupError != nil {
					return
				}
				action := "Apply group"
				if len(dialog.pending) != 0 {
					action = "Confirm move"
				}
				canApply := len(dialog.selected) != 0 && (dialog.ungroup || strings.TrimSpace(dialog.name) != "")
				if ui.PrimaryButton(c, a.T(action)).Height(44).Disabled(!canApply).Clicked() && open {
					a.saveConnectionGroup(dialog, catalog, c.Now())
					c.Invalidate()
				}
			})
		})
	}).Label(title)
	confirmationIntro(c, modal)
	if !open {
		a.connectionGroupEdit = nil
	}
}

func (a *App) connectionGroupFields(c *ui.Context, dialog *connectionGroupDialog, catalog []savedConnection) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.TextInput(c.Key("name"), &dialog.name).Label(a.T("Group name")).Placeholder(a.T("New or existing group name")).
			FillWidth().Height(44).Disabled(dialog.ungroup)
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			groups := bucketConnections(catalog, a.connectionGroupName)
			if len(groups) != 0 && groups[0].name != "" {
				ui.PopoverMenuButton(c, a.T("Choose existing group"), func(menu *ui.Menu) {
					for _, group := range groups {
						if group.name != "" && menu.Item(group.name).ID(group.key).Radio(domain.ConnectionGroupKey(dialog.name) == group.key).Chosen() {
							dialog.name, dialog.ungroup = group.name, false
						}
					}
				}).Height(44)
			}
			ui.Checkbox(c, &dialog.ungroup, a.T("Move to Ungrouped")).Height(44)
		})
		ui.TextInput(c.Key("query"), &dialog.query).Label(a.T("Find a connection")).Placeholder(a.T("Find a connection")).FillWidth().Height(44)
		query := strings.ToLower(strings.TrimSpace(dialog.query))
		shown := false
		for _, conn := range catalog {
			if dialog.section != conn.section || !a.matchesConnection(conn, query) {
				continue
			}
			shown = true
			selected := dialog.selected[conn.Ref]
			context := c.Key(conn.Ref.Key())
			ui.Column(context).FillWidth().Gap(2).Children(func() {
				ui.Checkbox(context, &selected, conn.name).MinHeight(38).FillWidth()
				detail := conn.protocol + " · " + conn.detail
				if group := a.connectionGroupName(conn); group != "" {
					detail += " · " + group
				}
				ui.Text(context, detail).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
			})
			if selected {
				dialog.selected[conn.Ref] = true
			} else {
				delete(dialog.selected, conn.Ref)
			}
		}
		if !shown {
			ui.Text(c, a.T("No matching connections.")).TextColor(c.Theme().TextMuted)
		}
	})
}

func (a *App) connectionGroupConfirmation(c *ui.Context, dialog *connectionGroupDialog, catalog []savedConnection, height float32) {
	target := dialog.name
	if dialog.ungroup {
		target = a.T("Ungrouped")
	}
	ui.Text(c, a.T("The following connections already belong to a group.")).FontSize(13)
	names := make(map[domain.ConnectionRef]string, len(catalog))
	for _, conn := range catalog {
		names[conn.Ref] = conn.name + " · " + conn.protocol + " · " + conn.detail
	}
	ui.Scroll(c).FillWidth().MaxHeight(max(54, min(height-220, 300))).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for _, move := range dialog.pending {
				ui.Column(c.Key(move.Ref.Key())).FillWidth().Gap(2).Children(func() {
					ui.Text(c, names[move.Ref]).Bold().FontSize(13)
					ui.Text(c, a.T("From %s to %s", move.From, target)).FontSize(12).TextColor(c.Theme().TextMuted)
				})
			}
		})
	})
}
