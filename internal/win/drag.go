//go:build windows

package win

var (
	procReleaseCapture = user32.NewProc("ReleaseCapture")
	procSendMessageW   = user32.NewProc("SendMessageW")
)

const (
	wmNCLButtonDown = 0x00A1
	htCaption       = 2
)

// BeginDrag hands the window to the system drag loop.
//
// The panel has no title bar, so the interface asks for this when the user
// presses the chrome strip. Telling Windows the click landed on the caption is
// what makes the window follow the mouse with native feel and snapping.
func BeginDrag(hwnd HWND) {
	procReleaseCapture.Call()
	procSendMessageW.Call(uintptr(hwnd), wmNCLButtonDown, htCaption, 0)
}
