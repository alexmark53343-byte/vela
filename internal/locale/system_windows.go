//go:build windows

package locale

import (
	"syscall"
	"unsafe"
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultLocaleName = kernel32.NewProc("GetUserDefaultLocaleName")
)

const localeNameMaxLength = 85

// System returns the user's Windows locale, such as "it-IT".
//
// This is what the assistant should answer in. A local tool that replies in
// English on an Italian desktop feels like a foreign object, and the user never
// asked to pick a language.
func System() string {
	buf := make([]uint16, localeNameMaxLength)
	n, _, _ := procGetUserDefaultLocaleName.Call(
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "en-US"
	}
	if name := syscall.UTF16ToString(buf[:n]); name != "" {
		return name
	}
	return "en-US"
}
