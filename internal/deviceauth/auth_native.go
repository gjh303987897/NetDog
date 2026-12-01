//go:build darwin || ios || android

package deviceauth

import (
	"context"

	"netdog/internal/deviceauth/platformauth"
)

func Supported() bool { return true }

func Verify(ctx context.Context, _ uintptr, reason, cancelLabel string) error {
	verifier, err := platformauth.NewVerifier()
	if err != nil {
		return err
	}
	defer verifier.Close()
	verified, err := verifier.Verify(ctx, reason, cancelLabel)
	if err != nil {
		return err
	}
	if !verified {
		return ErrNotVerified
	}
	return ctx.Err()
}
