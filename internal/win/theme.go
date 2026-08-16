//go:build windows

package win

import "golang.org/x/sys/windows/registry"

// Theme is the appearance the interface should render in.
type Theme string

const (
	ThemeLight Theme = "light"
	ThemeDark  Theme = "dark"
)

const personalizeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

// SystemTheme reports the appearance Windows is using for applications.
//
// Following the system is what a native-feeling utility does: the panel should
// be light frosted glass on a light desktop and neutral graphite on a dark one,
// without the user ever being asked.
func SystemTheme() Theme {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKey, registry.QUERY_VALUE)
	if err != nil {
		return ThemeDark
	}
	defer k.Close()

	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return ThemeDark
	}
	if v == 1 {
		return ThemeLight
	}
	return ThemeDark
}

// Glass materials, neutral by construction.
//
// The tint sits over the system blur, and any colour cast in it shows up
// magnified once it is laid over a whole panel. A blue-grey reads as a cold
// blue slab rather than as glass, so both materials are deliberately achromatic
// — the only colour in the interface is the single accent.
var (
	// GlassDark is a neutral graphite: dark enough for white text, open enough
	// that the desktop stays present behind it.
	GlassDark = Tint{R: 0x1C, G: 0x1C, B: 0x1E, A: 0x74}
	// GlassLight is the frosted white material, laid on thickly enough that
	// dark text stays readable over a busy wallpaper.
	GlassLight = Tint{R: 0xF6, G: 0xF6, B: 0xF7, A: 0xA8}
)

// GlassFor returns the material for a theme.
func GlassFor(t Theme) Tint {
	if t == ThemeLight {
		return GlassLight
	}
	return GlassDark
}
