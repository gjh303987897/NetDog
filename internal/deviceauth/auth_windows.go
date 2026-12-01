package deviceauth

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	combase                = windows.NewLazySystemDLL("combase.dll")
	roInitialize           = combase.NewProc("RoInitialize")
	roUninitialize         = combase.NewProc("RoUninitialize")
	roGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	windowsCreateString    = combase.NewProc("WindowsCreateString")
	windowsDeleteString    = combase.NewProc("WindowsDeleteString")

	// IUserConsentVerifierInterop, IAsyncOperation<UserConsentVerificationResult>, IAsyncInfo.
	iidVerifier = windows.GUID{Data1: 0x39e050c3, Data2: 0x4e74, Data3: 0x441a, Data4: [8]byte{0x8d, 0xc0, 0xb8, 0x11, 0x04, 0xdf, 0x94, 0x9c}}
	iidResult   = windows.GUID{Data1: 0xfd596ffd, Data2: 0x2318, Data3: 0x558f, Data4: [8]byte{0x9d, 0xbe, 0xd2, 0x1d, 0xf4, 0x37, 0x64, 0xa5}}
	iidInfo     = windows.GUID{Data1: 0x00000036, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// The desktop HWND-based API starts with the first Windows 11 release.
var helloSupported = sync.OnceValue(func() bool { return windows.RtlGetVersion().BuildNumber >= 22000 })

func Supported() bool { return helloSupported() }

type inspectable struct{ vtable *[11]uintptr }

func (o *inspectable) release() { syscall.SyscallN(o.vtable[2], uintptr(unsafe.Pointer(o))) }

func newHString(text string) (uintptr, bool) {
	units, err := windows.UTF16FromString(text)
	if err != nil {
		return 0, false
	}
	var value uintptr
	hr, _, _ := windowsCreateString.Call(uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)-1), uintptr(unsafe.Pointer(&value)))
	return value, int32(hr) >= 0
}

// Verify is called on a worker, leaving the owner HWND's message loop free
// while Windows Hello runs. WinRT objects stay in the worker's apartment.
func Verify(ctx context.Context, hwnd uintptr, reason, _ string) error {
	if !Supported() || hwnd == 0 {
		return errors.ErrUnsupported
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := roInitialize.Call(1); int32(hr) < 0 { // RO_INIT_MULTITHREADED
		return errors.ErrUnsupported
	}
	defer roUninitialize.Call()
	class, ok := newHString("Windows.Security.Credentials.UI.UserConsentVerifier")
	if !ok {
		return errors.ErrUnsupported
	}
	defer windowsDeleteString.Call(class)
	var factory *inspectable
	hr, _, _ := roGetActivationFactory.Call(class, uintptr(unsafe.Pointer(&iidVerifier)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 || factory == nil {
		return errors.ErrUnsupported
	}
	defer factory.release()
	message, ok := newHString(reason)
	if !ok {
		return ErrNotVerified
	}
	defer windowsDeleteString.Call(message)
	var operation *inspectable
	// The first six entries are IInspectable. The interop interface then
	// exposes RequestVerificationForWindowAsync as its first method.
	hr, _, _ = syscall.SyscallN(factory.vtable[6], uintptr(unsafe.Pointer(factory)), hwnd, message,
		uintptr(unsafe.Pointer(&iidResult)), uintptr(unsafe.Pointer(&operation)))
	if int32(hr) < 0 || operation == nil {
		return ErrNotVerified
	}
	defer operation.release()
	return waitHello(ctx, operation)
}

func waitHello(ctx context.Context, operation *inspectable) error {
	var info *inspectable
	hr, _, _ := syscall.SyscallN(operation.vtable[0], uintptr(unsafe.Pointer(operation)),
		uintptr(unsafe.Pointer(&iidInfo)), uintptr(unsafe.Pointer(&info)))
	if int32(hr) < 0 || info == nil {
		return ErrNotVerified
	}
	defer info.release()
	infoPtr := uintptr(unsafe.Pointer(info))
	defer syscall.SyscallN(info.vtable[10], infoPtr) // IAsyncInfo.Close
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		var status int32
		hr, _, _ := syscall.SyscallN(info.vtable[7], infoPtr, uintptr(unsafe.Pointer(&status))) // IAsyncInfo.Status
		if int32(hr) < 0 || status > 1 {
			return ErrNotVerified
		}
		if status == 1 { // Completed.
			var result int32 = -1
			hr, _, _ = syscall.SyscallN(operation.vtable[8], uintptr(unsafe.Pointer(operation)), uintptr(unsafe.Pointer(&result)))
			if int32(hr) >= 0 && result == 0 { // UserConsentVerificationResult.Verified
				return ctx.Err()
			}
			if int32(hr) >= 0 && (result == 1 || result == 2 || result == 3) {
				return errors.ErrUnsupported // Missing, unconfigured or disabled by policy.
			}
			return ErrNotVerified
		}
		select {
		case <-ctx.Done():
			syscall.SyscallN(info.vtable[9], infoPtr) // IAsyncInfo.Cancel
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
