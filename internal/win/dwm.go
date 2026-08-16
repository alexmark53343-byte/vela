//go:build windows

package win

import "unsafe"

func setDwmAttr(hwnd HWND, attr uint32, value uint32) bool {
	r, _, _ := procDwmSetWindowAttribute.Call(
		uintptr(hwnd), uintptr(attr),
		uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value),
	)
	return r == 0 // S_OK
}

// GlassOptions describes the desktop-composition material applied to a window.
type GlassOptions struct {
	// Acrylic requests the translucent, blurred backdrop. Falls back silently
	// on Windows builds that do not support it.
	Acrylic bool
	// Rounded applies the large corner radius.
	Rounded bool
	// DarkMode switches the non-client rendering to dark.
	DarkMode bool
	// BorderNone removes the system border colour so our own hairline border is
	// the only visible edge.
	BorderNone bool
	// Tint colours the frosted material. Zero means DefaultGlassTint.
	Tint Tint
}

// GlassResult reports which parts of the material actually took effect, so the
// UI can compensate (a stronger CSS tint when the system refused acrylic).
type GlassResult struct {
	AcrylicApplied bool
	RoundedApplied bool
}

// ApplyGlass installs the desktop-composition material.
//
// Real blur of the *desktop* behind the window can only come from DWM: CSS
// backdrop-filter inside WebView2 blurs page content, not what is behind the
// window. So the visual stack is: DWM acrylic backdrop, then a transparent
// WebView2, then our translucent CSS layers on top.
func ApplyGlass(hwnd HWND, opts GlassOptions) GlassResult {
	var res GlassResult

	if opts.DarkMode {
		setDwmAttr(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE, 1)
	}
	if opts.BorderNone {
		setDwmAttr(hwnd, DWMWA_BORDER_COLOR, DWMWA_COLOR_NONE)
	}
	if opts.Rounded {
		res.RoundedApplied = setDwmAttr(hwnd, DWMWA_WINDOW_CORNER_PREFERENCE, DWMWCP_ROUND)
	}
	if opts.Acrylic {
		// Deliberately no DwmExtendFrameIntoClientArea here.
		//
		// The "sheet of glass" trick is what a framed window needs to push a
		// backdrop into its client area. On a frameless WS_POPUP it does the
		// opposite of what we want: DWM then owns the whole client area and
		// paints over the embedded browser, leaving a blank pane of acrylic
		// with the interface invisible behind it.
		//
		// Prefer the composition acrylic, whose tint we control, and keep the
		// documented backdrop as the fallback for systems that refuse it.
		tint := opts.Tint
		if tint == (Tint{}) {
			tint = DefaultGlassTint
		}
		if ApplyAcrylicBlur(hwnd, tint) {
			res.AcrylicApplied = true
		} else {
			res.AcrylicApplied = setDwmAttr(hwnd, DWMWA_SYSTEMBACKDROP_TYPE, DWMSBT_TRANSIENTWINDOW)
		}
	}
	return res
}

// DefaultGlassTint is Vela's frosted material: a cool graphite laid over the
// system blur at an alpha low enough that the desktop stays legibly present
// behind it. Darker or more opaque than this and the panel stops reading as
// glass and starts reading as a grey box.
var DefaultGlassTint = Tint{R: 0x1B, G: 0x1C, B: 0x24, A: 0x70}
