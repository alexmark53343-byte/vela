//go:build windows

package win

import (
	"syscall"
	"unsafe"

	"github.com/alexm/vela/internal/locale"
)

var procGetUserDefaultLocaleName = kernel32.NewProc("GetUserDefaultLocaleName")

const localeNameMaxLength = 85

// SystemLocale returns the user's Windows locale, such as "it-IT".
//
// This is what the assistant should answer in. A local tool that replies in
// English on an Italian desktop feels like a foreign object, and the user never
// asked to pick a language.
func SystemLocale() string {
	buf := make([]uint16, localeNameMaxLength)
	n, _, _ := procGetUserDefaultLocaleName.Call(
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "en-US"
	}
	name := syscall.UTF16ToString(buf[:n])
	if name == "" {
		return "en-US"
	}
	return name
}

// LanguageName maps a locale onto the language's own name.
//
// The table lives in internal/locale so that the terminal build on a Mac,
// which cannot import anything from this package, resolves the same language
// from the same list.
func LanguageName(tag string) string { return locale.LanguageName(tag) }
