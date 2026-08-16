//go:build windows

package win

import "unsafe"

var procSetWindowCompositionAttribute = user32.NewProc("SetWindowCompositionAttribute")

// Accent states for the composition attribute.
const (
	accentDisabled                = 0
	accentEnableBlurBehind        = 3
	accentEnableAcrylicBlurBehind = 4

	wcaAccentPolicy = 19

	// Draw a border on every edge so the material has a defined boundary
	// instead of bleeding into the desktop.
	accentFlagsAllBorders = 0x20 | 0x40 | 0x80 | 0x100
)

type accentPolicy struct {
	AccentState   uint32
	AccentFlags   uint32
	GradientColor uint32 // 0xAABBGGRR
	AnimationID   uint32
}

type windowCompositionAttribData struct {
	Attrib uint32
	PvData unsafe.Pointer
	CbData uintptr
}

// Tint is the colour layered over the system blur, with the alpha that decides
// how much of the desktop survives.
type Tint struct {
	R, G, B, A uint8
}

// abgr packs the tint the way the composition API expects it.
func (t Tint) abgr() uint32 {
	return uint32(t.A)<<24 | uint32(t.B)<<16 | uint32(t.G)<<8 | uint32(t.R)
}

// ApplyAcrylicBlur turns the window into a sheet of frosted glass.
//
// This is the shell's own acrylic, reached through SetWindowCompositionAttribute
// rather than DWMWA_SYSTEMBACKDROP_TYPE. The documented backdrop is convenient
// but it applies the system's own heavy tint, which over a dark desktop
// collapses to near-black and reads as an opaque panel. Here the tint and its
// alpha are ours, so the material can stay genuinely translucent: the desktop
// is blurred behind it and still visibly present, which is the whole point of
// glass.
//
// The API is undocumented but has been stable since Windows 10 and is what
// every application with real acrylic uses. It is called defensively: if it is
// missing or refuses, the caller falls back to the documented backdrop.
func ApplyAcrylicBlur(hwnd HWND, tint Tint) bool {
	if err := procSetWindowCompositionAttribute.Find(); err != nil {
		return false
	}
	policy := accentPolicy{
		AccentState:   accentEnableAcrylicBlurBehind,
		AccentFlags:   accentFlagsAllBorders,
		GradientColor: tint.abgr(),
	}
	data := windowCompositionAttribData{
		Attrib: wcaAccentPolicy,
		PvData: unsafe.Pointer(&policy),
		CbData: unsafe.Sizeof(policy),
	}
	r, _, _ := procSetWindowCompositionAttribute.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&data)))
	return r != 0
}

// ClearAcrylicBlur removes the material again.
func ClearAcrylicBlur(hwnd HWND) {
	if err := procSetWindowCompositionAttribute.Find(); err != nil {
		return
	}
	policy := accentPolicy{AccentState: accentDisabled}
	data := windowCompositionAttribData{
		Attrib: wcaAccentPolicy,
		PvData: unsafe.Pointer(&policy),
		CbData: unsafe.Sizeof(policy),
	}
	procSetWindowCompositionAttribute.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&data)))
}
