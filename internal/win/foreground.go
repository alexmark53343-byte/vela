//go:build windows

package win

import "unsafe"

var (
	procGetWindowRect = user32.NewProc("GetWindowRect")
	procGetClassNameW = user32.NewProc("GetClassNameW")
)

// shellClasses are the desktop's own windows. They are permanently "fullscreen"
// and must never be mistaken for an application.
var shellClasses = map[string]bool{
	"Progman":                    true,
	"WorkerW":                    true,
	"Shell_TrayWnd":              true,
	"Windows.UI.Core.CoreWindow": true,
}

func className(hwnd HWND) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetClassNameW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return string(utf16Decode(buf[:n]))
}

func utf16Decode(s []uint16) []rune {
	out := make([]rune, 0, len(s))
	for _, c := range s {
		out = append(out, rune(c))
	}
	return out
}

// ForegroundIsFullscreen reports whether the focused window covers an entire
// monitor.
//
// This is how Vela knows to get out of the way. A registered global hotkey is
// consumed before the focused application ever sees it, so leaving Ctrl+Space
// bound while someone is playing a game would quietly break that combination
// inside the game — in Minecraft it is sprint-jump. Borderless-windowed games
// are covered too, because the test is geometric rather than a D3D mode check.
func ForegroundIsFullscreen() bool {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return false
	}
	hwnd := HWND(fg)
	if shellClasses[className(hwnd)] {
		return false
	}

	var wr RECT
	if r, _, _ := procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&wr))); r == 0 {
		return false
	}

	mon, _, _ := procMonitorFromWindow.Call(uintptr(hwnd), MONITOR_DEFAULTTONEAREST)
	if mon == 0 {
		return false
	}
	var mi MONITORINFO
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return false
	}
	return RectCoversMonitor(wr, mi.RcMonitor)
}

// RectCoversMonitor reports whether a window rectangle spans a whole monitor.
//
// Fullscreen windows are often a pixel or two larger than the monitor, so the
// comparison allows a small tolerance rather than demanding an exact match.
func RectCoversMonitor(window, monitor RECT) bool {
	const tolerance = 2
	return window.Left <= monitor.Left+tolerance &&
		window.Top <= monitor.Top+tolerance &&
		window.Right >= monitor.Right-tolerance &&
		window.Bottom >= monitor.Bottom-tolerance
}
