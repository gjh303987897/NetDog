package plugin

// Node is the native view protocol shared by guests and the host. Markdown is
// rendered by native controls; it never grants filesystem or network access.
type Node struct {
	Type          string  `json:"type"`
	Text          string  `json:"text,omitempty"`
	Event         string  `json:"event,omitempty"`
	Value         float64 `json:"value,omitempty"`
	Indeterminate bool    `json:"indeterminate,omitempty"`
	Children      []Node  `json:"children,omitempty"`
}
