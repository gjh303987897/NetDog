// Package platformauth binds device owner authentication on Apple and Android.
package platformauth

import (
	"context"
	"io"

	"github.com/egoist/mygo/native"
)

// Verifier requests a fresh operating system authentication. The result is true
// only when the system verifies the current user.
//
//mygo:native
type Verifier interface {
	io.Closer
	Verify(ctx context.Context, reason string, cancelLabel string) (bool, error)
}

// PrivateKeyText displays text on a mobile native view that clears it on
// deactivation, before the operating system can take an app switcher snapshot.
//
//mygo:native
type PrivateKeyText interface {
	native.View
	io.Closer
	Show(text string, foreground, background int) error
}
