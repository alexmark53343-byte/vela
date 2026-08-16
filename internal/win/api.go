//go:build windows

// Package win holds the thin, hand-rolled Win32 layer Vela sits on.
//
// Everything here is pure syscall: the project builds with CGO_ENABLED=0 so it
// ships as a single static .exe with no runtime to install.
package win

import (
	"syscall"
	"unsafe"
)

type (
	HANDLE uintptr
	HWND   = HANDLE
	HICON  = HANDLE
	HMENU  = HANDLE
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procSetFocus            = user32.NewProc("SetFocus")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procRegisterHotKey      = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey    = user32.NewProc("UnregisterHotKey")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procDestroyIcon         = user32.NewProc("DestroyIcon")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procMonitorFromPoint    = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procSetProcessDpiAware  = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	procAttachThreadInput   = user32.NewProc("AttachThreadInput")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")

	procGetModuleHandleW      = kernel32.NewProc("GetModuleHandleW")
	procCreateMutexW          = kernel32.NewProc("CreateMutexW")
	procGetCurrentThreadID    = kernel32.NewProc("GetCurrentThreadId")
	procShellNotifyIconW      = shell32.NewProc("Shell_NotifyIconW")
	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrame        = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
)

// Window styles.
const (
	WS_POPUP        = 0x80000000
	WS_VISIBLE      = 0x10000000
	WS_CLIPCHILDREN = 0x02000000

	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_TOPMOST    = 0x00000008
	WS_EX_NOACTIVATE = 0x08000000
)

// Window messages.
const (
	WM_DESTROY     = 0x0002
	WM_SIZE        = 0x0005
	WM_ACTIVATE    = 0x0006
	WM_SETFOCUS    = 0x0007
	WM_KILLFOCUS   = 0x0008
	WM_CLOSE       = 0x0010
	WM_QUIT        = 0x0012
	WM_ERASEBKGND  = 0x0014
	WM_ACTIVATEAPP = 0x001C
	WM_NCCALCSIZE  = 0x0083
	WM_COMMAND     = 0x0111
	WM_HOTKEY      = 0x0312
	WM_DPICHANGED  = 0x02E0
	WM_APP         = 0x8000

	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONUP     = 0x0205

	// Vela-private messages.
	WM_TRAYICON = WM_APP + 1
	WM_DISPATCH = WM_APP + 2
)

// ShowWindow commands.
const (
	SW_HIDE   = 0
	SW_SHOW   = 5
	SW_SHOWNA = 8
)

// SetWindowPos flags and z-order handles.
const (
	SWP_NOSIZE       = 0x0001
	SWP_NOMOVE       = 0x0002
	SWP_NOZORDER     = 0x0004
	SWP_NOACTIVATE   = 0x0010
	SWP_FRAMECHANGED = 0x0020
	SWP_SHOWWINDOW   = 0x0040
	SWP_HIDEWINDOW   = 0x0080

	HWND_TOPMOST = ^uintptr(0) // (HWND)-1
)

// Hotkey modifiers.
const (
	MOD_ALT      = 0x0001
	MOD_CONTROL  = 0x0002
	MOD_SHIFT    = 0x0004
	MOD_WIN      = 0x0008
	MOD_NOREPEAT = 0x4000
)

// Virtual key codes.
const (
	VK_SPACE  = 0x20
	VK_ESCAPE = 0x1B
	VK_RETURN = 0x0D
)

// Menu flags.
const (
	MF_STRING    = 0x0000
	MF_SEPARATOR = 0x0800
	MF_GRAYED    = 0x0001

	TPM_RIGHTBUTTON = 0x0002
	TPM_RETURNCMD   = 0x0100
	TPM_NONOTIFY    = 0x0080
)

// Shell_NotifyIcon.
const (
	NIM_ADD    = 0x0
	NIM_MODIFY = 0x1
	NIM_DELETE = 0x2

	NIF_MESSAGE = 0x1
	NIF_ICON    = 0x2
	NIF_TIP     = 0x4
)

// DWM window attributes (Windows 10/11).
const (
	DWMWA_USE_IMMERSIVE_DARK_MODE  = 20
	DWMWA_WINDOW_CORNER_PREFERENCE = 33
	DWMWA_BORDER_COLOR             = 34
	DWMWA_SYSTEMBACKDROP_TYPE      = 38

	DWMWCP_DEFAULT    = 0
	DWMWCP_DONOTROUND = 1
	DWMWCP_ROUND      = 2
	DWMWCP_ROUNDSMALL = 3

	DWMSBT_AUTO            = 0
	DWMSBT_NONE            = 1
	DWMSBT_MAINWINDOW      = 2 // Mica
	DWMSBT_TRANSIENTWINDOW = 3 // Acrylic
	DWMSBT_TABBEDWINDOW    = 4 // Mica Alt

	DWMWA_COLOR_NONE    = 0xFFFFFFFE
	DWMWA_COLOR_DEFAULT = 0xFFFFFFFF
)

// Misc.
const (
	IDC_ARROW = 32512

	IMAGE_ICON      = 1
	LR_LOADFROMFILE = 0x0010
	LR_DEFAULTSIZE  = 0x0040

	MONITOR_DEFAULTTONEAREST = 0x00000002

	DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = ^uintptr(3) // (HANDLE)-4
)

type POINT struct{ X, Y int32 }

type RECT struct{ Left, Top, Right, Bottom int32 }

func (r RECT) Width() int32  { return r.Right - r.Left }
func (r RECT) Height() int32 { return r.Bottom - r.Top }

type MSG struct {
	Hwnd    HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

type WNDCLASSEX struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   HANDLE
	Icon       HICON
	Cursor     HANDLE
	Background HANDLE
	MenuName   *uint16
	ClassName  *uint16
	IconSm     HICON
}

type MARGINS struct{ CxLeftWidth, CxRightWidth, CyTopHeight, CyBottomHeight int32 }

type MONITORINFO struct {
	CbSize    uint32
	RcMonitor RECT
	RcWork    RECT
	DwFlags   uint32
}

type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type NOTIFYICONDATA struct {
	CbSize           uint32
	HWnd             HWND
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            HICON
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         GUID
	HBalloonIcon     HICON
}

func utf16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		// Only fails on an embedded NUL. Degrade to an empty string rather than
		// panicking from inside the message loop.
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

func copyUTF16(dst []uint16, s string) {
	src := syscall.StringToUTF16(s)
	if len(src) > len(dst) {
		src = src[:len(dst)]
		src[len(src)-1] = 0
	}
	copy(dst, src)
}

var _ = unsafe.Sizeof(MSG{})
