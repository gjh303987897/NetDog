// Package public embeds assets shared by the native interface and the window.
package public

import _ "embed"

// AppIconPNG contains the application icon. Callers must treat it as read-only.
//
//go:embed icon.png
var AppIconPNG []byte
