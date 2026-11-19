package domain

import "math"

// SplitDirection is how child panes are arranged.
type SplitDirection string

const (
	SplitHorizontal SplitDirection = "horizontal"
	SplitVertical   SplitDirection = "vertical"
)

// PaneDirection locates a new pane or a neighbor relative to a terminal.
type PaneDirection string

const (
	PaneLeft  PaneDirection = "left"
	PaneRight PaneDirection = "right"
	PaneUp    PaneDirection = "up"
	PaneDown  PaneDirection = "down"
)

// Pane is a workspace leaf or a split node. SessionID identifies the leaf.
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

// Leaf reports whether the pane contains a single view.
func (p *Pane) Leaf() bool { return len(p.Children) == 0 }

// FilterPanes keeps the selected leaves and collapses splits with one side.
// It leaves the original tree intact and shares unmodified branches.
func FilterPanes(root *Pane, keep func(id string) bool) *Pane {
	if root == nil {
		return nil
	}
	if root.Leaf() {
		if keep(root.SessionID) {
			return root
		}
		return nil
	}
	if len(root.Children) != 2 {
		return nil
	}
	first := FilterPanes(root.Children[0], keep)
	second := FilterPanes(root.Children[1], keep)
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	if first == root.Children[0] && second == root.Children[1] {
		return root
	}
	return &Pane{Direction: root.Direction, Percent: root.Percent, Children: []*Pane{first, second}}
}

// SplitPane replaces a leaf with two children and returns the new root.
func SplitPane(root **Pane, sessionID, newSessionID string, direction SplitDirection) bool {
	if direction != SplitVertical && direction != SplitHorizontal {
		return false
	}
	return splitPane(root, sessionID, newSessionID, direction, false)
}

func SplitPaneToward(root **Pane, sessionID, newSessionID string, direction PaneDirection) bool {
	switch direction {
	case PaneLeft, PaneRight:
		return splitPane(root, sessionID, newSessionID, SplitVertical, direction == PaneLeft)
	case PaneUp, PaneDown:
		return splitPane(root, sessionID, newSessionID, SplitHorizontal, direction == PaneUp)
	default:
		return false
	}
}

func splitPane(root **Pane, sessionID, newSessionID string, direction SplitDirection, before bool) bool {
	if root == nil || newSessionID == "" || newSessionID == sessionID || findPane(*root, newSessionID) != nil {
		return false
	}
	target := findPane(*root, sessionID)
	if target == nil {
		return false
	}
	leaf := &Pane{SessionID: target.SessionID}
	target.SessionID = ""
	target.Direction = direction
	target.Percent = 50
	target.Children = []*Pane{leaf, {SessionID: newSessionID}}
	if before {
		target.Children[0], target.Children[1] = target.Children[1], target.Children[0]
	}
	return true
}

// AdjacentPane uses the layout proportions to select a spatial neighbor.
// Navigation stops at the workspace edge and never crosses into another tab.
func AdjacentPane(root *Pane, sessionID string, direction PaneDirection) string {
	type rect struct {
		id         string
		x, y, w, h float64
	}
	var leaves []rect
	var walk func(*Pane, rect)
	walk = func(node *Pane, r rect) {
		if node == nil {
			return
		}
		if node.Leaf() {
			r.id = node.SessionID
			leaves = append(leaves, r)
			return
		}
		if len(node.Children) != 2 {
			return
		}
		percent := float64(node.Percent) / 100
		if percent <= 0 || percent >= 1 || math.IsNaN(percent) {
			percent = .5
		}
		first, second := r, r
		if node.Direction == SplitVertical {
			first.w, second.x, second.w = r.w*percent, r.x+r.w*percent, r.w*(1-percent)
		} else {
			first.h, second.y, second.h = r.h*percent, r.y+r.h*percent, r.h*(1-percent)
		}
		walk(node.Children[0], first)
		walk(node.Children[1], second)
	}
	walk(root, rect{w: 1, h: 1})
	var origin rect
	found := false
	for _, r := range leaves {
		if r.id == sessionID {
			origin, found = r, true
			break
		}
	}
	if !found {
		return ""
	}
	best, distance, offset := "", math.Inf(1), math.Inf(1)
	for _, r := range leaves {
		if r.id == sessionID {
			continue
		}
		var gap, overlap, center float64
		switch direction {
		case PaneLeft:
			gap = origin.x - r.x - r.w
			overlap = min(origin.y+origin.h, r.y+r.h) - max(origin.y, r.y)
			center = math.Abs(origin.y + origin.h/2 - r.y - r.h/2)
		case PaneRight:
			gap = r.x - origin.x - origin.w
			overlap = min(origin.y+origin.h, r.y+r.h) - max(origin.y, r.y)
			center = math.Abs(origin.y + origin.h/2 - r.y - r.h/2)
		case PaneUp:
			gap = origin.y - r.y - r.h
			overlap = min(origin.x+origin.w, r.x+r.w) - max(origin.x, r.x)
			center = math.Abs(origin.x + origin.w/2 - r.x - r.w/2)
		case PaneDown:
			gap = r.y - origin.y - origin.h
			overlap = min(origin.x+origin.w, r.x+r.w) - max(origin.x, r.x)
			center = math.Abs(origin.x + origin.w/2 - r.x - r.w/2)
		default:
			return ""
		}
		if gap < -1e-6 || overlap <= 1e-6 {
			continue
		}
		if gap < distance-1e-6 || math.Abs(gap-distance) < 1e-6 && center < offset {
			best, distance, offset = r.id, gap, center
		}
	}
	return best
}

// SwapPanes exchanges sessions between two existing leaves. Split axes and
// proportions belong to positions and remain unchanged; sessions keep their
// identities, connections and workspace ownership.
func SwapPanes(root *Pane, firstID, secondID string) bool {
	if firstID == "" || secondID == "" || firstID == secondID {
		return false
	}
	first, second := findPane(root, firstID), findPane(root, secondID)
	if first == nil || second == nil {
		return false
	}
	first.SessionID, second.SessionID = second.SessionID, first.SessionID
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
