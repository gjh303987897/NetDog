package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	maxPluginViewDepth = 12
	maxPluginViewNodes = 500
)

type pluginView struct {
	Root     *pluginNode
	Error    string
	Selected string
}

type pluginNode struct {
	Type          string        `json:"type"`
	Text          string        `json:"text,omitempty"`
	Event         string        `json:"event,omitempty"`
	Children      []*pluginNode `json:"children,omitempty"`
	Value         float64       `json:"value,omitempty"`
	Indeterminate bool          `json:"indeterminate,omitempty"`
}

// RefreshPluginView asks a running plugin for its declared view.
func (a *App) RefreshPluginView(id string) {
	if a.Plugins == nil {
		return
	}
	go func() {
		raw, err := a.Plugins.Call(id, "view.get", nil, 5*time.Second)
		view := &pluginView{}
		if err != nil {
			view.Error = err.Error()
		} else {
			var root pluginNode
			if err := json.Unmarshal(raw, &root); err != nil {
				view.Error = "invalid view: " + err.Error()
			} else if count, err := validatePluginNode(&root, 0); err != nil {
				view.Error = err.Error()
			} else if count > maxPluginViewNodes {
				view.Error = fmt.Sprintf("view has %d nodes (max %d)", count, maxPluginViewNodes)
			} else {
				view.Root = &root
			}
		}
		a.update(func() {
			if a.Plugins.State(id) == "running" {
				a.pluginViews[id] = view
			}
		})
	}()
}

// PluginView returns a plugin's current view.
func (a *App) PluginView(id string) *pluginView {
	return a.pluginViews[id]
}

// TriggerPluginViewEvent forwards a button event and reloads the view.
func (a *App) TriggerPluginViewEvent(pluginID, event string) {
	if a.Plugins == nil || event == "" {
		return
	}
	go func() {
		_, err := a.Plugins.Call(pluginID, "view.event", map[string]any{"id": event}, 5*time.Second)
		if err != nil {
			a.update(func() {
				a.pluginViews[pluginID] = &pluginView{Error: err.Error()}
			})
			return
		}
		a.RefreshPluginView(pluginID)
	}()
}

func validatePluginNode(node *pluginNode, depth int) (int, error) {
	if node == nil {
		return 0, fmt.Errorf("view node is null")
	}
	if depth > maxPluginViewDepth {
		return 0, fmt.Errorf("view is deeper than %d", maxPluginViewDepth)
	}
	switch node.Type {
	case "column", "row":
	case "text":
		if strings.TrimSpace(node.Text) == "" {
			return 0, fmt.Errorf("text node is empty")
		}
	case "button":
		if node.Text == "" || node.Event == "" {
			return 0, fmt.Errorf("button needs text and event")
		}
	case "progress":
		if math.IsNaN(node.Value) || math.IsInf(node.Value, 0) || node.Value < 0 || node.Value > 1 {
			return 0, fmt.Errorf("progress must be between 0 and 1")
		}
	case "markdown":
		if len(node.Text) > 256<<10 {
			return 0, fmt.Errorf("Markdown exceeds 256 KiB")
		}
	default:
		return 0, fmt.Errorf("unknown view node %q", node.Type)
	}
	count := 1
	for _, child := range node.Children {
		childCount, err := validatePluginNode(child, depth+1)
		if err != nil {
			return 0, err
		}
		count += childCount
		if count > maxPluginViewNodes {
			return count, nil
		}
	}
	return count, nil
}
