package domain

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
	Children  []*Pane        `json:"children,omitempty"`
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
