package app

import (
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
)

type toolKind uint8

const (
	toolFiles toolKind = iota
	toolMonitor
)

type workspaceTool struct {
	owner  string
	kind   toolKind
	scroll *ui.ScrollState
}

func (a *App) paneOwner(id string) string {
	if tool, ok := a.toolPanes[id]; ok {
		return tool.owner
	}
	return id
}

func (a *App) workspaceRoot(id string) string {
	owner := a.paneOwner(id)
	if session, ok := a.session(owner); ok && session.RootID != "" {
		return session.RootID
	}
	return owner
}

func (a *App) activePane() string {
	if a.activeTool != "" && a.paneOwner(a.activeTool) == a.Active {
		return a.activeTool
	}
	return a.Active
}

func (a *App) requestPaneFocus(id string) {
	a.Active = a.paneOwner(id)
	if a.Active != id {
		a.activeTool, a.pendingToolFocus, a.pendingTerminalFocus = id, id, ""
	} else {
		a.activeTool, a.pendingToolFocus, a.pendingTerminalFocus = "", "", id
	}
}

func (a *App) toolPaneID(owner string, kind toolKind) string {
	for id, tool := range a.toolPanes {
		if tool.owner == owner && tool.kind == kind {
			return id
		}
	}
	return ""
}

func (a *App) toolSplitRoot(owner string) *domain.Pane {
	rootID := a.workspaceRoot(owner)
	if root := a.splitTrees[rootID]; root != nil {
		return root
	}
	return &domain.Pane{SessionID: rootID}
}

func (a *App) canAddToolPane(owner string, kind toolKind) bool {
	if a.splitFits(a.toolSplitRoot(owner), owner, domain.PaneLeft, a.toolMinimum(kind)) {
		return true
	}
	message := "Not enough space to open the file manager."
	if kind == toolMonitor {
		message = "Not enough space to open the system monitor."
	}
	a.rejectPane(a.workspaceRoot(owner), "", message)
	return false
}

func (a *App) addToolPane(owner string, kind toolKind) {
	rootID := a.workspaceRoot(owner)
	root := a.toolSplitRoot(owner)
	id := a.newSessionID()
	if domain.SplitPaneToward(&root, owner, id, domain.PaneLeft) {
		a.paneLimit = paneLimitNotice{}
		a.splitTrees[rootID] = root
		tool := workspaceTool{owner: owner, kind: kind}
		if kind == toolMonitor {
			tool.scroll = &ui.ScrollState{}
		}
		a.toolPanes[id] = tool
		a.focusNewPane(id)
	}
}

func (a *App) closeToolPane(id string) {
	tool, ok := a.toolPanes[id]
	if !ok {
		return
	}
	rootID := a.workspaceRoot(id)
	next := domain.FilterPanes(a.splitTrees[rootID], func(paneID string) bool { return paneID != id })
	if next == nil || next.Leaf() {
		delete(a.splitTrees, rootID)
	} else {
		a.splitTrees[rootID] = next
	}
	if a.activePane() == id {
		a.requestPaneFocus(tool.owner)
	}
	delete(a.toolPanes, id)
	delete(a.openingPanes, id)
	switch tool.kind {
	case toolFiles:
		a.closeFileManager(tool.owner)
	case toolMonitor:
		a.stopMonitor(tool.owner)
		delete(a.monitorData, tool.owner)
	}
	a.refresh()
}

// Tool panes are live views. Save the layout of the real terminals so an
// older vault or the next launch can restore it without a tool connection.
func (a *App) terminalLayouts() map[string]*domain.Pane {
	if len(a.toolPanes) == 0 {
		return a.splitTrees
	}
	layouts := make(map[string]*domain.Pane, len(a.splitTrees))
	for id, root := range a.splitTrees {
		layout := domain.FilterPanes(root, func(id string) bool {
			return a.toolPanes[id].owner == ""
		})
		if layout != nil && !layout.Leaf() {
			layouts[id] = layout
		}
	}
	return layouts
}
