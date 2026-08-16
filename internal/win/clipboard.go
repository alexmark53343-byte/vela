//go:build windows

package win

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

// SetClipboardText puts text on the Windows clipboard.
//
// Ownership of the memory transfers to the clipboard on success, so it must not
// be freed afterwards; on any failure before that hand-over it must be, or the
// process leaks a block per attempt.
func SetClipboardText(text string) error {
	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("text cannot be copied: %w", err)
	}
	size := uintptr(len(utf16) * 2)

	handle, _, err := procGlobalAlloc.Call(gmemMoveable, size)
	if handle == 0 {
		return fmt.Errorf("GlobalAlloc: %w", err)
	}

	ptr, _, _ := procGlobalLock.Call(handle)
	if ptr == 0 {
		procGlobalFree.Call(handle)
		return fmt.Errorf("GlobalLock failed")
	}
	// The copy goes through RtlMoveMemory rather than a Go slice built over the
	// returned address. Turning that uintptr back into an unsafe.Pointer is the
	// documented misuse vet warns about: the block is not Go-managed, so nothing
	// stops the collector from moving whatever the compiler thinks it points at.
	// Passing both addresses as syscall arguments keeps them uintptr throughout.
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&utf16[0])), size)
	procGlobalUnlock.Call(handle)

	if r, _, err := procOpenClipboard.Call(0); r == 0 {
		procGlobalFree.Call(handle)
		return fmt.Errorf("the clipboard is in use by another program: %w", err)
	}
	defer procCloseClipboard.Call()

	procEmptyClipboard.Call()
	if r, _, err := procSetClipboardData.Call(cfUnicodeText, handle); r == 0 {
		procGlobalFree.Call(handle)
		return fmt.Errorf("SetClipboardData: %w", err)
	}
	return nil
}
