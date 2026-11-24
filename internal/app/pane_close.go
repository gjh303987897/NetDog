package app

import (
	"maps"
	"slices"

	"netdog/internal/domain"
	"netdog/internal/i18n"
)

// closePane closes one terminal. When it owns a split workspace, promote a
// surviving session into the same tab position without changing session IDs
// or reconnecting any of the other terminals.
func (a *App) closePane(id string) {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	if _, ok := a.toolPanes[id]; ok {
		a.closeToolPane(id)
		return
	}
	if !a.confirmSSHClose(id, true) {
		a.closeTerminalPane(id)
	}
}

func (a *App) closeTerminalPane(id string) {
	session, found := a.session(id)
	if !found {
		return
	}
	rootID := session.RootID
	if rootID == "" {
		rootID = id
	}
	var next *domain.Pane
	var remaining []string
	focusIndex := 0
	if root := a.splitTrees[rootID]; root != nil {
		focusIndex = slices.Index(domain.PaneSessions(root), id)
		if focusIndex == -1 {
			return
		}
		next = domain.FilterPanes(root, func(paneID string) bool { return a.paneOwner(paneID) != id })
		remaining = domain.PaneSessions(next)
	}
	newRootID := rootID
	promote := id == rootID && len(remaining) > 0
	var promoted domain.Session
	if promote {
		for _, paneID := range remaining {
			if session, ok := a.session(paneID); ok {
				newRootID, promoted = paneID, session
				break
			}
		}
		promoted.RootID = ""
		promoted.CustomTitle = session.CustomTitle
	}
	sessions := make([]domain.Session, 0, len(a.Sessions)-1)
	closedIndex := 0
	for _, current := range a.Sessions {
		if current.ID == id {
			closedIndex = len(sessions)
			if promote {
				sessions = append(sessions, promoted)
			}
			continue
		}
		if promote {
			if current.ID == newRootID {
				continue
			}
			if current.RootID == rootID {
				current.RootID = newRootID
			}
		}
		sessions = append(sessions, current)
	}
	layouts := maps.Clone(a.splitTrees)
	delete(layouts, rootID)
	if next != nil && !next.Leaf() {
		layouts[newRootID] = next
	}
	active := a.Active
	nextFocus := active
	if active == id {
		active = ""
		if len(remaining) > 0 {
			active = a.paneOwner(remaining[min(focusIndex, len(remaining)-1)])
		} else {
			// Select a neighboring top-level tab, skipping its child panes.
			for i := closedIndex; i < len(sessions); i++ {
				if sessions[i].RootID == "" {
					active = sessions[i].ID
					break
				}
			}
			if active == "" {
				for i := min(closedIndex-1, len(sessions)-1); i >= 0; i-- {
					if sessions[i].RootID == "" {
						active = sessions[i].ID
						break
					}
				}
			}
		}
		nextFocus = active
		if len(remaining) > 0 {
			nextFocus = remaining[min(focusIndex, len(remaining)-1)]
		}
	}
	oldSessions, oldLayouts, oldActive := a.Sessions, a.splitTrees, a.Active
	a.Sessions, a.splitTrees, a.Active = sessions, layouts, active
	if a.persist() != nil {
		a.Sessions, a.splitTrees, a.Active = oldSessions, oldLayouts, oldActive
		a.notice = i18n.M("Could not save pane layout. Please try again.")
		return
	}
	// Commit the layout before releasing resources so a save failure leaves
	// every live session usable, and a late connection cannot reopen this pane.
	a.closeTerminal(id)
	if a.focusedTerminal == id {
		a.focusedTerminal = ""
	}
	if oldActive == id {
		a.requestPaneFocus(nextFocus)
	}
	a.reconcileMonitor()
	a.refresh()
}
