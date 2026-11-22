// Package brand defines the identity shared by NetDog's entry points.
package brand

import "os"

const (
	Name       = "NetDog"
	Slug       = "netdog"
	Identifier = "app.netdog.desktop"
)

// Env reads a NetDog setting, with the previous prefix as a fallback for
// existing installations and build scripts.
func Env(setting string) string {
	if value := os.Getenv("NETDOG_" + setting); value != "" {
		return value
	}
	return os.Getenv("NETCATTY_" + setting)
}
