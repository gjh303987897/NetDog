package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

type connectionGroupManagement struct {
	source      string
	name        string
	mergeTarget string
	disband     bool
	err         i18n.Message
}

func (a *App) connectionGroupManagementView(c *ui.Context) {
	dialog := a.connectionGroupAdmin
	if dialog == nil {
		return
	}
	// Include profiles hidden on mobile so an operation always applies to
	// the whole group, even when opened from a filtered service page.
	catalog := a.savedConnections(true)
	var members []domain.ConnectionGroupMember
	names := make(map[string]string)
	for _, conn := range catalog {
		name := a.connectionGroupName(conn)
		key := domain.ConnectionGroupKey(name)
		if key == dialog.source {
			members = append(members, conn.ConnectionGroupMember)
		}
		if _, exists := names[key]; key != "" && !exists {
			names[key] = name
		}
	}
	unavailable := a.store == nil || a.connectionGroupError != nil || a.proxmox.loadError != nil || a.database.loadError != nil
	open := true
	title := "Rename group"
	if dialog.disband {
		title = "Disband group"
	} else if dialog.mergeTarget != "" {
		title = "Merge groups"
	}
	width, _ := c.Size()
	modal := ui.Modal(c.Key("manage-connection-group"), &open, func() {
		ui.Column(c).Width(max(160, min(width-48, 460))).Gap(10).Children(func() {
			ui.Text(c, a.T(title)).Bold().FontSize(20)
			sourceName := names[dialog.source]
			step := ui.Column(c.Key("group-step")).FillWidth()
			contentMotionFor(c, step, title, true, ui.Pose{Y: 6, Fade: .2}, confirmationDuration)
			step.Children(func() {
				switch {
				case unavailable:
					ui.Text(c, a.T("Connection groups are unavailable.")).TextColor(c.Theme().Danger)
				case len(members) == 0:
					ui.Text(c, a.T("This group is no longer available.")).TextColor(c.Theme().Danger)
				case dialog.disband:
					ui.Text(c, a.T("Move all %d connections in %s to Ungrouped?", len(members), sourceName))
				case dialog.mergeTarget != "":
					ui.Text(c, a.T("%s already exists. Move all %d connections from %s into it?", dialog.mergeTarget, len(members), sourceName))
				default:
					ui.TextInput(c.Key("group-name"), &dialog.name).Label(a.T("Group name")).FillWidth().Height(44)
				}
			})
			if !dialog.err.Empty() {
				ui.Text(c, dialog.err.Text(a.Locale())).FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Wrap().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, a.T("Cancel")).Height(44).Clicked() {
					a.connectionGroupAdmin = nil
				}
				if unavailable || len(members) == 0 {
					return
				}
				if dialog.mergeTarget != "" && ui.Button(c, a.T("Choose another name")).Height(44).Clicked() {
					dialog.mergeTarget = ""
					dialog.err = i18n.Message{}
					c.Invalidate()
					return
				}
				action := "Save"
				if dialog.disband {
					action = "Confirm disband"
				} else if dialog.mergeTarget != "" {
					action = "Confirm merge"
				}
				if ui.PrimaryButton(c, a.T(action)).Height(44).Disabled(!dialog.disband && strings.TrimSpace(dialog.name) == "").Clicked() && open {
					a.applyConnectionGroupManagement(dialog, names, members, c.Now())
					c.Invalidate()
				}
			})
		})
	}).Label(a.T(title))
	confirmationIntro(c, modal)
	if !open {
		a.connectionGroupAdmin = nil
	}
}

func (a *App) applyConnectionGroupManagement(dialog *connectionGroupManagement, names map[string]string, members []domain.ConnectionGroupMember, now time.Time) {
	target := strings.TrimSpace(dialog.name)
	if dialog.disband {
		target = ""
	}
	targetKey := domain.ConnectionGroupKey(target)
	existing := names[targetKey]
	merging := targetKey != dialog.source && existing != ""
	if merging && dialog.mergeTarget != existing {
		dialog.mergeTarget = existing
		dialog.err = i18n.Message{}
		return
	}
	if merging {
		target = existing
	} else if dialog.mergeTarget != "" {
		dialog.mergeTarget = ""
		dialog.err = i18n.M("This group is no longer available.")
		return
	}
	next := a.connectionGroups.ReassignGroup(members, dialog.source, target, merging)
	if dialog.err = a.persistConnectionGroups(next); dialog.err.Empty() {
		if merging || dialog.disband {
			changed := make(map[domain.ConnectionRef]bool, len(members))
			for _, member := range members {
				changed[member.Ref] = true
			}
			a.showGroupMove(target, changed, now)
		}
		a.connectionGroupAdmin = nil
	}
}
