//go:build windows

package win

import "unsafe"

var procMessageBoxW = user32.NewProc("MessageBoxW")

const (
	mbOK            = 0x00000000
	mbIconError     = 0x00000010
	mbSetForeground = 0x00010000
	mbTopMost       = 0x00040000
)

// MessageBox shows a blocking system dialog. It exists only for failures that
// happen before the panel can be drawn: with -H windowsgui there is no console
// for the user to read.
func MessageBox(title, text string) {
	procMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		mbOK|mbIconError|mbSetForeground|mbTopMost)
}
