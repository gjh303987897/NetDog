// Package deviceauth verifies the device owner through the operating system.
package deviceauth

import "errors"

// ErrNotVerified indicates that the system did not verify the user.
var ErrNotVerified = errors.New("device owner was not verified")
