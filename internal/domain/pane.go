package domain

import "math"

// SplitDirection is how child panes are arranged.
type SplitDirection string

const (
	SplitHorizontal SplitDirection = "horizontal"
	SplitVertical   SplitDirection = "vertical"
)

// Pane is a terminal leaf or a split node.
type Pane struct {
	SessionID string         `json:"sessionId,omitempty"`
	Direction SplitDirection `json:"direction,omitempty"`
	// Percent is the space taken by the first child. Older vaults omit it.
	Percent  float32 `json:"percent,omitempty"`
	Children []*Pane `json:"children,omitempty"`
}

// NormalizePane copies a binary layout, restoring missing proportions to 50%.
// Invalid, duplicate or excessively nested leaves discard the layout so the
// caller can restore its sessions as ordinary tabs instead.
func NormalizePane(root *Pane) *Pane {
	seen := make(map[string]bool)
	var normalize func(*Pane, int) *Pane
	normalize = func(p *Pane, depth int) *Pane {
		if p == nil || depth > 32 {
			return nil
		}
		if p.Leaf() {
			if p.SessionID == "" || seen[p.SessionID] {
				return nil
			}
			seen[p.SessionID] = true
			return &Pane{SessionID: p.SessionID}
		}
		if len(p.Children) != 2 || (p.Direction != SplitHorizontal && p.Direction != SplitVertical) {
			return nil
		}
		first, second := normalize(p.Children[0], depth+1), normalize(p.Children[1], depth+1)
		if first == nil || second == nil {
			return nil
		}
		percent := p.Percent
		if percent <= 0 || percent >= 100 || math.IsNaN(float64(percent)) {
			percent = 50
		}
		return &Pane{Direction: p.Direction, Percent: percent, Children: []*Pane{first, second}}
	}
	return normalize(root, 0)
}

// Leaf reports whether the pane is a terminal.
func (p *Pane) Leaf() bool { return len(p.Children) == 0 }

// SplitPane replaces a leaf with two children and returns the new root.
func SplitPane(root **Pane, sessionID, newSessionID string, direction SplitDirection) bool {
	target := findPane(*root, sessionID)
	if target == nil {
		return false
	}
	leaf := &Pane{SessionID: target.SessionID}
	target.SessionID = ""
	target.Direction = direction
	target.Percent = 50
	target.Children = []*Pane{leaf, {SessionID: newSessionID}}
	return true
}

// RemovePane removes a leaf and collapses single-child nodes. It returns
// whether the leaf was found and the remaining root, if any.
func RemovePane(root *Pane, sessionID string) (*Pane, bool) {
	removed := false
	var remove func(*Pane) *Pane
	remove = func(node *Pane) *Pane {
		if node == nil {
			return nil
		}
		if node.Leaf() {
			if node.SessionID == sessionID {
				removed = true
				return nil
			}
			return node
		}
		children := node.Children[:0]
		for _, child := range node.Children {
			if next := remove(child); next != nil {
				children = append(children, next)
			}
		}
		node.Children = children
		switch len(node.Children) {
		case 0:
			return nil
		case 1:
			return node.Children[0]
		default:
			return node
		}
	}
	next := remove(root)
	return next, removed
}

// PaneSessions returns leaves in visual order.
func PaneSessions(root *Pane) []string {
	var out []string
	var walk func(*Pane)
	walk = func(node *Pane) {
		if node == nil {
			return
		}
		if node.Leaf() {
			if node.SessionID != "" {
				out = append(out, node.SessionID)
			}
			return
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(root)
	return out
}

func findPane(node *Pane, sessionID string) *Pane {
	if node == nil {
		return nil
	}
	if node.Leaf() {
		if node.SessionID == sessionID {
			return node
		}
		return nil
	}
	for _, child := range node.Children {
		if found := findPane(child, sessionID); found != nil {
			return found
		}
	}
	return nil
}
