// Package locale answers one question: what language should Vela speak?
//
// It lives apart from the Windows layer because the answer matters on every
// system Vela runs on, and because a terminal on a Mac has to reach it without
// dragging in a window class and a message loop.
package locale

import "strings"

// LanguageName maps a locale tag onto the language's own name, which is what a
// model responds to best: asking for "Italiano" beats asking for "it-IT".
func LanguageName(tag string) string {
	code := strings.ToLower(tag)
	if i := strings.IndexAny(code, "-_"); i > 0 {
		code = code[:i]
	}
	if name, ok := names[code]; ok {
		return name
	}
	return "English"
}

var names = map[string]string{
	"it": "Italiano", "en": "English", "es": "Español", "fr": "Français",
	"de": "Deutsch", "pt": "Português", "nl": "Nederlands", "pl": "Polski",
	"ru": "Русский", "tr": "Türkçe", "sv": "Svenska", "da": "Dansk",
	"no": "Norsk", "fi": "Suomi", "cs": "Čeština", "el": "Ελληνικά",
	"ro": "Română", "hu": "Magyar", "uk": "Українська", "ja": "日本語",
	"ko": "한국어", "zh": "中文", "ar": "العربية", "he": "עברית",
}

// Language is the display language of this machine, already resolved to a name
// the model understands.
func Language() string { return LanguageName(System()) }
