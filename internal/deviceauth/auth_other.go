//go:build !darwin && !ios && !android && !windows

package deviceauth

import (
	"context"
	"errors"
)

func Supported() bool { return false }

func Verify(context.Context, uintptr, string, string) error { return errors.ErrUnsupported }
