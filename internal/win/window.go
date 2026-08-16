//go:build windows

package win

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// Proc is a per-window message handler. Returning handled=false lets the
// message fall through to DefWindowProc.
type Proc func(hwnd HWND, msg uint32, wparam, lparam uintptr) (result uintptr, handled bool)

// Window is a Vela-owned top-level window. We create and own the HWND rather
// than letting the WebView2 wrapper do it, because the popup needs a custom
// frame, custom hit-testing, hide-instead-of-close, and a message loop it
// shares with the tray icon and the global hotkey.
type Window struct {
	Hwnd HWND
	proc Proc
}

var (
	windowsMu sync.RWMutex
	windows   = map[HWND]*Window{}

	// pendingWindow receives messages sent during CreateWindowEx, before the
	// HWND is known. Safe because window creation only ever happens on the
	// single UI thread.
	pendingWindow *Window

	wndProcCallback = syscall.NewCallback(dispatchWndProc)

	classesMu sync.Mutex
	classes   = map[string]bool{}

	// dispatchQueue carries closures that must run on the UI thread.
	dispatchMu    sync.Mutex
	dispatchQueue []func()
	dispatchHwnd  HWND
)

func dispatchWndProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	windowsMu.RLock()
	w := windows[hwnd]
	windowsMu.RUnlock()
	if w == nil && pendingWindow != nil {
		w = pendingWindow
		w.Hwnd = hwnd
		windowsMu.Lock()
		windows[hwnd] = w
		windowsMu.Unlock()
		pendingWindow = nil
	}

	if msg == WM_DISPATCH {
		runDispatchQueue()
		return 0
	}

	if w != nil && w.proc != nil {
		if res, handled := w.proc(hwnd, msg, wparam, lparam); handled {
			return res
		}
	}

	if msg == WM_DESTROY {
		windowsMu.Lock()
		delete(windows, hwnd)
		windowsMu.Unlock()
	}

	r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wparam, lparam)
	return r
}

// InitProcess sets up process-wide window behaviour. Call once, early, from the
// UI thread.
func InitProcess() {
	// Per-monitor DPI v2 keeps the popup crisp on mixed-DPI multi-monitor
	// setups; it is a no-op on Windows versions that predate it.
	procSetProcessDpiAware.Call(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)
}

func moduleHandle() HANDLE {
	h, _, _ := procGetModuleHandleW.Call(0)
	return HANDLE(h)
}

func ensureClass(name string) error {
	classesMu.Lock()
	defer classesMu.Unlock()
	if classes[name] {
		return nil
	}
	cursor, _, _ := procLoadCursorW.Call(0, IDC_ARROW)
	wc := WNDCLASSEX{
		Style:      0x0020 | 0x00020000, // CS_OWNDC | CS_DROPSHADOW
		WndProc:    wndProcCallback,
		Instance:   moduleHandle(),
		Cursor:     HANDLE(cursor),
		Background: 0, // painted by DWM + WebView2; never erase to a solid brush
		ClassName:  utf16Ptr(name),
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("RegisterClassExW(%s): %w", name, err)
	}
	classes[name] = true
	return nil
}

// Options describes a window to create.
type Options struct {
	ClassName string
	Title     string
	Style     uint32
	ExStyle   uint32
	X, Y      int32
	Width     int32
	Height    int32
	Proc      Proc
	// MessageOnly creates an invisible HWND_MESSAGE window, used for the tray
	// icon and hotkey pump.
	MessageOnly bool
}

const hwndMessage = ^uintptr(2) // (HWND)-3

// NewWindow creates a window. Must be called from the UI thread.
func NewWindow(opts Options) (*Window, error) {
	if err := ensureClass(opts.ClassName); err != nil {
		return nil, err
	}
	w := &Window{proc: opts.Proc}
	pendingWindow = w

	var parent uintptr
	if opts.MessageOnly {
		parent = hwndMessage
	}

	hwnd, _, err := procCreateWindowExW.Call(
		uintptr(opts.ExStyle),
		uintptr(unsafe.Pointer(utf16Ptr(opts.ClassName))),
		uintptr(unsafe.Pointer(utf16Ptr(opts.Title))),
		uintptr(opts.Style),
		uintptr(opts.X), uintptr(opts.Y),
		uintptr(opts.Width), uintptr(opts.Height),
		parent, 0, uintptr(moduleHandle()), 0,
	)
	pendingWindow = nil
	if hwnd == 0 {
		return nil, fmt.Errorf("CreateWindowExW(%s): %w", opts.ClassName, err)
	}
	w.Hwnd = HWND(hwnd)
	windowsMu.Lock()
	windows[w.Hwnd] = w
	windowsMu.Unlock()
	return w, nil
}

func (w *Window) Destroy() {
	if w == nil || w.Hwnd == 0 {
		return
	}
	procDestroyWindow.Call(uintptr(w.Hwnd))
}

func (w *Window) Show() {
	procShowWindow.Call(uintptr(w.Hwnd), SW_SHOW)
}

func (w *Window) Hide() {
	procShowWindow.Call(uintptr(w.Hwnd), SW_HIDE)
}

func (w *Window) Visible() bool {
	r, _, _ := procIsWindowVisible.Call(uintptr(w.Hwnd))
	return r != 0
}

func (w *Window) ClientRect() RECT {
	var r RECT
	procGetClientRect.Call(uintptr(w.Hwnd), uintptr(unsafe.Pointer(&r)))
	return r
}

func (w *Window) SetPos(x, y, cx, cy int32, flags uint32) {
	procSetWindowPos.Call(uintptr(w.Hwnd), HWND_TOPMOST,
		uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), uintptr(flags))
}

// DPI returns the window DPI (96 = 100%).
func (w *Window) DPI() int32 {
	r, _, _ := procGetDpiForWindow.Call(uintptr(w.Hwnd))
	if r == 0 {
		return 96
	}
	return int32(r)
}

// Focus brings the window to the front and gives it keyboard focus.
//
// Windows normally refuses SetForegroundWindow from a background process. The
// hotkey path is exempt, but to be robust when the call comes from elsewhere we
// briefly attach to the foreground thread's input queue, which is the standard
// workaround.
func (w *Window) Focus() {
	fg, _, _ := procGetForegroundWindow.Call()
	if HWND(fg) == w.Hwnd {
		procSetFocus.Call(uintptr(w.Hwnd))
		return
	}
	var fgThread uintptr
	if fg != 0 {
		fgThread, _, _ = procGetWindowThreadPID.Call(fg, 0)
	}
	self, _, _ := procGetCurrentThreadID.Call()
	attached := false
	if fgThread != 0 && fgThread != self {
		r, _, _ := procAttachThreadInput.Call(self, fgThread, 1)
		attached = r != 0
	}
	procSetForegroundWindow.Call(uintptr(w.Hwnd))
	procSetFocus.Call(uintptr(w.Hwnd))
	if attached {
		procAttachThreadInput.Call(self, fgThread, 0)
	}
}

// CenterOnActiveMonitor positions the window horizontally centred and slightly
// above centre on the monitor holding the mouse cursor, which is where the user
// is looking when they hit the hotkey.
func (w *Window) CenterOnActiveMonitor(width, height int32) {
	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	mon, _, _ := procMonitorFromPoint.Call(uintptr(pt.X), uintptr(pt.Y), MONITOR_DEFAULTTONEAREST)
	if mon == 0 {
		mon, _, _ = procMonitorFromWindow.Call(uintptr(w.Hwnd), MONITOR_DEFAULTTONEAREST)
	}
	var mi MONITORINFO
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return
	}
	work := mi.RcWork
	x := work.Left + (work.Width()-width)/2
	// Golden-ish vertical placement: the panel sits above the optical centre.
	y := work.Top + (work.Height()-height)*38/100
	if y < work.Top {
		y = work.Top
	}
	w.SetPos(x, y, width, height, SWP_NOACTIVATE)
}

// PostDispatch schedules fn to run on the UI thread.
func PostDispatch(fn func()) {
	dispatchMu.Lock()
	dispatchQueue = append(dispatchQueue, fn)
	hwnd := dispatchHwnd
	dispatchMu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(uintptr(hwnd), WM_DISPATCH, 0, 0)
	}
}

// SetDispatchTarget nominates the window whose message queue carries dispatched
// closures.
func SetDispatchTarget(hwnd HWND) {
	dispatchMu.Lock()
	dispatchHwnd = hwnd
	dispatchMu.Unlock()
}

func runDispatchQueue() {
	dispatchMu.Lock()
	queue := dispatchQueue
	dispatchQueue = nil
	dispatchMu.Unlock()
	for _, fn := range queue {
		fn()
	}
}

// RunMessageLoop pumps messages until WM_QUIT. It locks the OS thread: every
// window, the tray icon and the hotkey all belong to this one thread.
func RunMessageLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var msg MSG
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		// GetMessage returns 0 on WM_QUIT and -1 on error.
		if int32(r) <= 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// Quit posts WM_QUIT, ending RunMessageLoop.
func Quit() {
	procPostQuitMessage.Call(0)
}

// SingleInstance takes a named mutex. It reports false when another Vela is
// already running, so the second launch can bow out instead of fighting over
// the global hotkey.
func SingleInstance(name string) (bool, error) {
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(utf16Ptr(name))))
	if h == 0 {
		return false, fmt.Errorf("CreateMutexW: %w", err)
	}
	const errAlreadyExists = 183
	if errno, ok := err.(syscall.Errno); ok && uintptr(errno) == errAlreadyExists {
		return false, nil
	}
	return true, nil
}

// IsForeground reports whether this window currently owns the foreground.
//
// Windows can refuse SetForegroundWindow to a background process, in which case
// the window appears but never receives keyboard input. Knowing which happened
// is the difference between a working launcher and one that flashes and dies.
func (w *Window) IsForeground() bool {
	fg, _, _ := procGetForegroundWindow.Call()
	return HWND(fg) == w.Hwnd
}
