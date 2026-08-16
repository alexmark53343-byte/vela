//go:build windows

// Package ui hosts the floating popup: a Vela-owned window with an embedded
// WebView2 and a JSON bridge to the Go core.
package ui

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/jchv/go-webview2/pkg/edge"

	"github.com/alexm/vela/internal/logx"
	"github.com/alexm/vela/internal/win"
)

// Handler answers a call from the interface. Returning an error surfaces as a
// rejected promise on the JavaScript side.
type Handler func(method string, params json.RawMessage) (any, error)

// Options configures the popup window.
type Options struct {
	// Width and Height are logical pixels at 100% scaling.
	Width, Height int32
	// URL is the document to load.
	URL string
	// Acrylic requests the DWM translucent backdrop.
	Acrylic bool
	// HideOnBlur dismisses the panel when the user clicks away, the behaviour
	// people expect from a launcher.
	HideOnBlur bool
	// DataPath is where WebView2 keeps its user data folder.
	DataPath string
	Handler  Handler
	Log      *logx.Logger
}

// Popup is the floating panel.
type Popup struct {
	opts     Options
	window   *win.Window
	chromium *edge.Chromium
	glass    win.GlassResult

	mu      sync.Mutex
	ready   bool
	visible bool
	// height is the current logical height, driven by the interface as its
	// content grows.
	height int32
	// suppressBlurHide holds the panel open while a confirmation or a long
	// action is in flight.
	suppressBlurHide bool
	// shownAt timestamps the last Show, so the activation churn it causes can
	// be told apart from the user genuinely clicking away.
	shownAt time.Time

	onHide func()
}

// New creates the popup window and embeds the browser. It must run on the UI
// thread, and blocks until WebView2 has initialised.
func New(opts Options) (*Popup, error) {
	if opts.Width == 0 {
		opts.Width = 720
	}
	if opts.Height == 0 {
		opts.Height = 220
	}
	p := &Popup{opts: opts, height: opts.Height}

	w, err := win.NewWindow(win.Options{
		ClassName: "VelaPopup",
		Title:     "Vela",
		Style:     win.WS_POPUP | win.WS_CLIPCHILDREN,
		ExStyle:   win.WS_EX_TOOLWINDOW | win.WS_EX_TOPMOST,
		X:         -32000, Y: -32000, // created off-screen, positioned on first show
		Width: opts.Width, Height: opts.Height,
		Proc: p.wndProc,
	})
	if err != nil {
		return nil, err
	}
	p.window = w

	p.glass = win.ApplyGlass(w.Hwnd, win.GlassOptions{
		Acrylic:    opts.Acrylic,
		Rounded:    true,
		DarkMode:   true,
		BorderNone: true,
	})

	p.chromium = edge.NewChromium()
	p.chromium.DataPath = opts.DataPath
	p.chromium.MessageCallback = p.onMessage
	// The interface never needs the camera, microphone, location or
	// notifications; denying by default means a compromised page cannot ask.
	p.chromium.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)

	if ok := p.chromium.Embed(uintptr(w.Hwnd)); !ok {
		w.Destroy()
		return nil, fmt.Errorf("failed to initialise WebView2 (is the runtime installed?)")
	}
	// The panel window is created hidden and off-screen so it can be measured
	// before it is ever seen. A controller embedded into a hidden parent starts
	// invisible and stays that way even once the window is shown, so make it
	// visible explicitly rather than inheriting whatever state it was born in.
	if err := p.chromium.Show(); err != nil && opts.Log != nil {
		opts.Log.Warn("popup.controller_show_failed", map[string]any{"error": err.Error()})
	}
	p.chromium.Resize()
	p.applyTransparency()
	p.hardenBrowser()
	p.chromium.Init(bridgeScript)
	p.chromium.Navigate(opts.URL)
	return p, nil
}

// applyTransparency makes the browser surface see-through so the DWM acrylic
// backdrop behind it becomes the material of the panel.
func (p *Popup) applyTransparency() {
	ctrl := p.chromium.GetController()
	if ctrl == nil {
		return
	}
	ctrl2 := ctrl.GetICoreWebView2Controller2()
	if ctrl2 == nil {
		// Older runtimes cannot do transparent backgrounds. The interface
		// compensates with an opaque backdrop layer.
		p.glass.AcrylicApplied = false
		return
	}
	if err := ctrl2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 0, R: 0, G: 0, B: 0}); err != nil {
		p.glass.AcrylicApplied = false
	}
}

func (p *Popup) hardenBrowser() {
	settings, err := p.chromium.GetSettings()
	if err != nil || settings == nil {
		return
	}
	// No context menu, no browser accelerators, no status bar: this is a
	// product surface, not a browser window.
	settings.PutAreDefaultContextMenusEnabled(false)
	settings.PutIsStatusBarEnabled(false)
	settings.PutAreDevToolsEnabled(false)
	settings.PutIsZoomControlEnabled(false)
}

// Acrylic reports whether the system actually granted the translucent backdrop,
// so the interface can thicken its own tint when it did not.
func (p *Popup) Acrylic() bool { return p.glass.AcrylicApplied }

// OnHide registers a callback fired whenever the panel is dismissed.
func (p *Popup) OnHide(fn func()) { p.onHide = fn }

func (p *Popup) wndProc(hwnd win.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch msg {
	case win.WM_SIZE:
		if p.chromium != nil {
			p.chromium.Resize()
		}
		return 0, true

	case win.WM_ERASEBKGND:
		// Never paint a background: the DWM backdrop and the browser own every
		// pixel, and erasing would flash opaque grey on resize.
		return 1, true

	case win.WM_CLOSE:
		// The panel is resident. Closing means hiding.
		p.Hide()
		return 0, true

	case win.WM_ACTIVATEAPP:
		if wparam == 0 {
			p.onDeactivated()
		}
		return 0, false

	case win.WM_DPICHANGED:
		p.mu.Lock()
		h := p.height
		p.mu.Unlock()
		p.resizeTo(h)
		return 0, true
	}
	return 0, false
}

// SetBusy holds the panel open across a confirmation or a long-running action.
func (p *Popup) SetBusy(busy bool) {
	p.mu.Lock()
	p.suppressBlurHide = busy
	p.mu.Unlock()
}

func (p *Popup) scale() float64 {
	dpi := p.window.DPI()
	if dpi <= 0 {
		return 1
	}
	return float64(dpi) / 96.0
}

// Show positions the panel on the monitor under the cursor and focuses it.
func (p *Popup) Show() {
	p.mu.Lock()
	h := p.height
	p.visible = true
	p.mu.Unlock()

	s := p.scale()
	p.window.CenterOnActiveMonitor(int32(float64(p.opts.Width)*s), int32(float64(h)*s))
	p.window.Show()
	p.window.Focus()
	p.chromium.Focus()

	p.mu.Lock()
	p.shownAt = time.Now()
	p.mu.Unlock()

	p.logDebug("panel.shown", map[string]any{"foreground": p.window.IsForeground()})
	p.Emit("panel.shown", nil)
}

// exitDuration matches the interface's exit transition. Hiding the window
// instantly would cut the animation off mid-frame, so the host waits for it.
const exitDuration = 150 * time.Millisecond

// Hide dismisses the panel without tearing anything down.
func (p *Popup) Hide() {
	p.mu.Lock()
	if !p.visible {
		p.mu.Unlock()
		return
	}
	p.visible = false
	p.mu.Unlock()

	p.Emit("panel.hiding", nil)
	time.AfterFunc(exitDuration, func() {
		win.PostDispatch(func() {
			p.mu.Lock()
			// The hotkey may have brought the panel back during the exit
			// animation. Do not hide it out from under the user.
			reshown := p.visible
			p.mu.Unlock()
			if reshown {
				return
			}
			p.window.Hide()
			p.Emit("panel.hidden", nil)
			if p.onHide != nil {
				p.onHide()
			}
		})
	})
}

// Visible reports whether the panel is showing. It tracks intent rather than
// the window handle, so a panel mid-exit already counts as dismissed.
func (p *Popup) Visible() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.visible
}

// Toggle is what the global hotkey calls.
func (p *Popup) Toggle() {
	if p.Visible() {
		p.Hide()
		return
	}
	p.Show()
}

// resizeTo applies a new logical height, keeping the panel centred.
func (p *Popup) resizeTo(logicalHeight int32) {
	if logicalHeight < 120 {
		logicalHeight = 120
	}
	if logicalHeight > 900 {
		logicalHeight = 900
	}
	p.mu.Lock()
	p.height = logicalHeight
	visible := p.visible
	p.mu.Unlock()

	if !visible {
		return
	}
	s := p.scale()
	p.window.CenterOnActiveMonitor(int32(float64(p.opts.Width)*s), int32(float64(logicalHeight)*s))
}

// Destroy tears the popup down.
func (p *Popup) Destroy() {
	if p.window != nil {
		p.window.Destroy()
	}
}

func (p *Popup) logDebug(event string, fields map[string]any) {
	if p.opts.Log != nil {
		p.opts.Log.Debug(event, fields)
	}
}

// activationGrace covers the focus churn Windows generates while a window is
// coming to the front.
//
// Focus() briefly attaches to the foreground thread's input queue so the system
// will accept SetForegroundWindow from a background process. That hand-off makes
// Windows send WM_ACTIVATEAPP(0) to the very window that is opening. Taken at
// face value it reads as "the user clicked away", and the panel dismissed itself
// roughly 200 ms after every single hotkey press.
const activationGrace = 450 * time.Millisecond

// onDeactivated decides whether losing activation really means the user has
// moved on.
func (p *Popup) onDeactivated() {
	p.mu.Lock()
	suppressed := p.suppressBlurHide
	visible := p.visible
	sinceShown := time.Since(p.shownAt)
	p.mu.Unlock()

	p.logDebug("panel.deactivated", map[string]any{
		"hide_on_blur": p.opts.HideOnBlur,
		"suppressed":   suppressed,
		"visible":      visible,
		"since_shown":  sinceShown.Milliseconds(),
	})

	if !visible || suppressed || !p.opts.HideOnBlur || sinceShown < activationGrace {
		return
	}
	// Confirm the focus actually settled elsewhere. A transient loss during a
	// z-order change must not close a panel the user is still using.
	time.AfterFunc(90*time.Millisecond, func() {
		win.PostDispatch(func() {
			if p.window.IsForeground() {
				return
			}
			p.Hide()
		})
	})
}

// SetHideOnBlur changes the dismiss-on-focus-loss behaviour while running, so
// the setting takes effect the moment the user flips it.
func (p *Popup) SetHideOnBlur(hide bool) {
	p.mu.Lock()
	p.opts.HideOnBlur = hide
	p.mu.Unlock()
}

// SetTheme swaps the window material and tells the interface which palette to
// render. Called at startup and whenever the appearance changes, so the panel
// tracks Windows without a restart.
func (p *Popup) SetTheme(theme win.Theme) {
	p.glass = win.ApplyGlass(p.window.Hwnd, win.GlassOptions{
		Acrylic:    p.opts.Acrylic,
		Rounded:    true,
		DarkMode:   theme == win.ThemeDark,
		BorderNone: true,
		Tint:       win.GlassFor(theme),
	})
	p.Emit("theme.changed", map[string]any{
		"theme":   string(theme),
		"acrylic": p.glass.AcrylicApplied,
	})
}
