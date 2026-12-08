package app

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/filemanager"
)

type fileManagerGraphicalState struct {
	list       ui.ListState
	prompt     string
	input      string
	terminalIn string
	directory  string
	first      string
	positions  map[string]string
}

func (a *App) graphicalFilesView(c *ui.Context, id string, pane *fileManagerPane, mobile bool) {
	state := pane.session.Snapshot()
	view := &pane.graphical
	direction := float32(8)
	pathChanged := state.Path != view.directory
	if pathChanged {
		if view.directory != "" {
			if len(view.positions) >= 32 {
				clear(view.positions)
			}
			if view.positions == nil {
				view.positions = make(map[string]string)
			}
			view.positions[view.directory] = view.first
			oldPath, newPath := view.directory, state.Path
			if terminal, ok := a.session(id); ok && terminal.Local {
				oldPath, newPath = filepath.ToSlash(oldPath), filepath.ToSlash(newPath)
			}
			if newPath != "" && strings.HasPrefix(oldPath, strings.TrimRight(newPath, "/")+"/") {
				direction = -8
			}
		}
		view.list = ui.ListState{Handle: view.list.Handle}
		view.directory, view.first = state.Path, ""
		for i, entry := range state.Entries {
			if entry.Path == view.positions[state.Path] {
				view.list.ScrollTo(i, ui.Start)
				break
			}
		}
	}
	canAct := !state.Busy && state.Path != "" && state.Prompt == ""
	canNavigate := canAct || state.Navigating
	surface := ui.Column(c.Key("graphical-files")).Grow(1).FillWidth().MinHeight(0).MinWidth(0).Gap(5).Padding(6, 10)
	surface.Children(func() {
		ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "↑").Label(a.T("Parent directory")).Height(40).Disabled(!canNavigate).Clicked() {
				pane.session.Act(filemanager.ParentDirectory, "")
			}
			if ui.Button(c, state.Path).Label(a.T("Go to directory")).Tooltip(state.Path).
				Grow(1).MinWidth(0).Height(40).Disabled(!canAct).Clicked() {
				pane.session.Act(filemanager.GoToDirectory, "")
			}
			if ui.Button(c, "↻").Label(a.T("Refresh")).Height(40).Disabled(!canAct).Clicked() {
				pane.session.Act(filemanager.ReloadDirectory, "")
			}
			if state.Busy {
				ui.Spinner(c.Key("working")).Size(16, 16).Label(a.T("Working…"))
			}
		})
		a.fileManagerPrompt(c, pane, state)
		if state.Filter != "" {
			ui.Text(c, a.T("Filter")+": "+state.Filter).SingleLine().FontSize(12)
		}

		selected := -1
		if len(state.Entries) > 0 {
			selected = state.Cursor
		}
		if !pathChanged {
			if first, last := view.list.Visible(); first <= last && first < len(state.Entries) {
				view.first = state.Entries[first].Path
			}
		}
		view.list.Selected = &selected
		view.list.Key = func(i int) any { return state.Entries[i].Path }
		view.list.Label = func(i int) string { return state.Entries[i].Name }
		tapped := -1
		clip := ui.Box(c.Key("directory-clip")).Grow(1).FillWidth().MinHeight(0).Clip()
		clip.Children(func() {
			body := ui.Column(c.Key("directory-view")).Fill().MinHeight(0)
			// Capture the direction on the frame that commits the new path.
			offset := ui.Local(body, "directory-direction", func() float32 { return direction })
			if pathChanged {
				*offset = direction
			}
			contentMotionFor(c, body, state.Path, state.Path != "", ui.Pose{X: *offset, Fade: .22}, 160*time.Millisecond)
			body.Children(func() {
				list := ui.List(c.Key("file-list"), &view.list, len(state.Entries), func(i int) {
					entry := state.Entries[i]
					ui.Row(c).FillWidth().MinWidth(0).Gap(8).MinHeight(44).AlignItems(ui.Center).PaddingX(6).Children(func() {
						checked := state.Selected[entry.Path]
						if ui.Checkbox(c, &checked, "").Label(a.T("Select %s", entry.Name)).Disabled(!canAct).Changed() {
							pane.session.Act(filemanager.ToggleEntry, entry.Path)
						}
						name := entry.Name
						if entry.Mode.IsDir() {
							name += "/"
						}
						row := ui.Text(c, name).SingleLine().Grow(1).MinWidth(0)
						if mobile && row.RowClicked() {
							tapped = i
						}
						if !mobile && state.Path != "" && !entry.Mode.IsDir() {
							ui.Text(c, formatBytes(entry.Size)).SingleLine().FontSize(11).TextColor(c.Theme().TextMuted)
						}
					})
				}).Grow(1).FillWidth().MinHeight(0).Label(a.T("File list")).Disabled(!canNavigate).Children(func() {
					if canAct && len(state.Entries) == 0 {
						ui.Text(c, a.T("This directory is empty")).TextColor(c.Theme().TextMuted).Padding(6)
					}
				})
				if !mobile {
					focus := list
					if !canNavigate {
						// Keep workspace shortcuts available while the list is disabled.
						focus = surface.Focusable().FocusRing(false)
						if list.FocusWithin() {
							focus.Focus()
						}
					} else if surface.Focused() {
						list.Focus()
					}
					a.toolPaneFocus(focus, a.toolPaneID(id, toolFiles))
				}
				if canNavigate && tapped >= 0 {
					entry := state.Entries[tapped]
					if entry.Mode.IsDir() {
						pane.session.Act(filemanager.OpenEntry, entry.Path)
					} else if canAct {
						pane.session.Act(filemanager.SelectEntry, entry.Path)
						if !a.Settings.FilePreviewDisabled {
							pane.setPreviewOpen(true)
						}
					}
					return
				}
				if canNavigate && selected >= 0 && selected < len(state.Entries) {
					entry := state.Entries[selected]
					switch {
					case list.Submitted() && entry.Mode.IsDir():
						pane.session.Act(filemanager.OpenEntry, entry.Path)
					case list.Submitted() && canAct:
						pane.session.Act(filemanager.ActivateEntry, entry.Path)
					case canAct && list.Shortcut(0, ui.KeySpace):
						pane.session.Act(filemanager.ToggleEntry, entry.Path)
					case canAct && list.Changed():
						pane.session.Act(filemanager.SelectEntry, entry.Path)
					}
				}
			})
		})
	})
}

func (a *App) fileManagerActionsButton(c *ui.Context, id string, pane *fileManagerPane, height float32) {
	state := pane.session.Snapshot()
	session, _ := a.session(id)
	ui.PopoverMenuButton(c, a.T("File actions"), func(m *ui.Menu) {
		a.graphicalFileMenu(m, pane, state, !session.Local)
	}).PaddingX(fileManagerToolbarPadding).Height(height).Shrink(0).Disabled(state.Busy || state.Path == "" || state.Prompt != "")
}

func (a *App) graphicalFileMenu(m *ui.Menu, pane *fileManagerPane, state filemanager.State, remote bool) {
	hasCurrent := state.Cursor >= 0 && state.Cursor < len(state.Entries)
	if m.Item(a.T("Open")).Disabled(!hasCurrent).Chosen() && hasCurrent {
		pane.session.Act(filemanager.ActivateEntry, state.Entries[state.Cursor].Path)
	}
	action := func(label string, kind filemanager.FileAction, enabled bool) {
		if m.Item(a.T(label)).Disabled(!enabled).Chosen() {
			pane.session.Act(kind, "")
		}
	}
	hasSelection := hasCurrent || len(state.Selected) > 0
	action("New directory", filemanager.CreateDirectory, true)
	action("Rename", filemanager.RenameEntry, hasCurrent)
	action("Copy", filemanager.CopyEntries, hasSelection)
	action("Cut", filemanager.CutEntries, hasSelection)
	action("Paste", filemanager.PasteEntries, state.Clipboard > 0)
	action("Delete", filemanager.DeleteEntries, hasSelection)
	action("Clear selection", filemanager.ClearSelection, len(state.Selected) > 0)
	if remote {
		action("Upload", filemanager.UploadFiles, true)
		action("Download", filemanager.DownloadSelection, hasSelection)
	}
	action("Filter", filemanager.FilterEntries, true)
	if state.Hidden {
		action("Hide hidden files", filemanager.ToggleHidden, true)
	} else {
		action("Show hidden files", filemanager.ToggleHidden, true)
	}
	for _, option := range []struct {
		label string
		sort  domain.FileSort
		act   filemanager.FileAction
	}{
		{"Name", domain.FileSortName, filemanager.SortByName},
		{"Size", domain.FileSortSize, filemanager.SortBySize},
		{"Date modified", domain.FileSortModified, filemanager.SortByModified},
	} {
		if m.Item(a.T("Sort by %s", strings.ToLower(a.T(option.label)))).Radio(state.Sort == option.sort).Chosen() {
			pane.session.Act(option.act, "")
		}
	}
}

func (a *App) fileManagerPrompt(c *ui.Context, pane *fileManagerPane, state filemanager.State) bool {
	view := &pane.graphical
	if state.Prompt == "" {
		view.prompt, view.input = "", ""
		return false
	}
	if view.prompt != state.Prompt {
		view.prompt, view.input = state.Prompt, state.Input
	}
	label := a.T(state.PromptLabel())
	ui.Column(c.Key(state.Prompt)).FillWidth().Gap(4).Children(func() {
		ui.Text(c, label).FontSize(12)
		ui.Row(c).FillWidth().Gap(5).Children(func() {
			input := ui.TextInput(c, &view.input).Label(label).Autocorrect(false).
				Capitalize(ui.CapitalizeNone).Grow(1).MinWidth(0).Height(44)
			cancel := ui.Button(c, a.T("Cancel")).Height(44).Clicked() || input.Shortcut(0, ui.KeyEscape)
			submit := ui.Button(c, a.T("Apply")).Height(44).Clicked() || input.Submitted()
			if cancel {
				pane.session.Act(filemanager.CancelPrompt, "")
			} else if submit {
				pane.session.Act(filemanager.SubmitPrompt, view.input)
			}
		})
	})
	return true
}
