//go:build windows

package win

import (
	"strings"
	"syscall"
	"unsafe"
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

// LanguageName maps a locale onto the language's own name, which is what a
// model responds to best: asking for "Italiano" beats asking for "it-IT".
func LanguageName(locale string) string {
	code := strings.ToLower(locale)
	if i := strings.IndexAny(code, "-_"); i > 0 {
		code = code[:i]
	}
	names := map[string]string{
		"it": "Italiano", "en": "English", "es": "Español", "fr": "Français",
		"de": "Deutsch", "pt": "Português", "nl": "Nederlands", "pl": "Polski",
		"ru": "Русский", "tr": "Türkçe", "sv": "Svenska", "da": "Dansk",
		"no": "Norsk", "fi": "Suomi", "cs": "Čeština", "el": "Ελληνικά",
		"ro": "Română", "hu": "Magyar", "uk": "Українська", "ja": "日本語",
		"ko": "한국어", "zh": "中文", "ar": "العربية", "he": "עברית",
	}
	if name, ok := names[code]; ok {
		return name
	}
	return "English"
}
