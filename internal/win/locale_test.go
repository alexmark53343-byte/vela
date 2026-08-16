//go:build windows

package win

import "testing"

func TestLanguageNameUsesTheLanguagesOwnName(t *testing.T) {
	// Models respond better to "Italiano" than to "it-IT".
	cases := map[string]string{
		"it-IT": "Italiano", "it": "Italiano",
		"en-US": "English", "es-ES": "Español",
		"de-DE": "Deutsch", "pt-BR": "Português",
		"ja-JP": "日本語",
	}
	for locale, want := range cases {
		if got := LanguageName(locale); got != want {
			t.Errorf("LanguageName(%q) = %q, want %q", locale, got, want)
		}
	}
}

func TestUnknownLocaleFallsBackToEnglish(t *testing.T) {
	for _, locale := range []string{"", "xx-YY", "zz"} {
		if got := LanguageName(locale); got != "English" {
			t.Errorf("LanguageName(%q) = %q, want English", locale, got)
		}
	}
}

func TestSystemLocaleIsAlwaysUsable(t *testing.T) {
	// Whatever Windows reports, the caller must get something it can pass to a
	// model rather than an empty string.
	if got := SystemLocale(); got == "" {
		t.Error("SystemLocale returned nothing")
	}
	if got := LanguageName(SystemLocale()); got == "" {
		t.Error("the system locale did not map to a language name")
	}
}
