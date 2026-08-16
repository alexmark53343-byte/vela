//go:build windows

// Package shell is Vela's resident Windows presence: the tray icon, the global
// hotkey, and the popup they drive. It owns the UI thread and the message loop.
package shell

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/alexm/vela/internal/appstate"
	"github.com/alexm/vela/internal/brand"
	"github.com/alexm/vela/internal/config"
	"github.com/alexm/vela/internal/hardware"
	"github.com/alexm/vela/internal/logx"
	"github.com/alexm/vela/internal/model"
	"github.com/alexm/vela/internal/paths"
	"github.com/alexm/vela/internal/ui"
	"github.com/alexm/vela/internal/uiweb"
	"github.com/alexm/vela/internal/win"
)

// Version is stamped at build time; 0.x means experimental, per the spec's
// versioning rules.
var Version = "0.1.0"

const (
	hotkeyID = 1

	menuOpen        = 1001
	menuSettings    = 1002
	menuModel       = 1003
	menuRules       = 1004
	menuHistory     = 1005
	menuDiagnostics = 1006
	menuQuit        = 1099
)

// Shell is the resident application.
type Shell struct {
	log    *logx.Logger
	cfg    *config.Store
	state  *appstate.Machine
	server *uiweb.Server

	host  *win.Window
	tray  *win.TrayIcon
	icon  win.HICON
	popup *ui.Popup

	hotkeyLabel string
	hotkeyOK    bool
	// hotkeySuspended is set while a fullscreen application owns the screen.
	hotkeySuspended bool

	// openable holds the paths the last result offered. The panel may ask to
	// open only these: a bridge that accepted any path would let page script
	// launch Explorer on anything it liked.
	openable map[string]bool
	// pending holds a plan waiting for the user to agree to it.
	pending      *pending
	pendingToken string

	models        *model.Manager
	modelCancel   context.CancelFunc
	installCancel context.CancelFunc

	mu       sync.RWMutex
	profile  hardware.Profile
	capab    hardware.Capability
	detected bool
}

// New wires the shell together. It does not create windows.
func New(log *logx.Logger, cfg *config.Store, state *appstate.Machine) *Shell {
	return &Shell{log: log, cfg: cfg, state: state}
}

// Run creates the windows, starts detection, and pumps messages until quit.
// It must be called from the goroutine that locked the UI thread.
func (s *Shell) Run() error {
	win.InitProcess()

	server, err := uiweb.Start()
	if err != nil {
		return fmt.Errorf("start ui server: %w", err)
	}
	s.server = server
	defer s.server.Close()

	if err := s.createHostWindow(); err != nil {
		return err
	}
	defer s.tray.Remove()

	if err := s.createPopup(); err != nil {
		return err
	}
	defer s.popup.Destroy()

	if err := s.startModelManager(); err != nil {
		return fmt.Errorf("start model manager: %w", err)
	}
	defer s.shutdownModels()

	s.popup.SetTheme(s.effectiveTheme())
	s.bindHotkey()
	s.watchFullscreen()
	s.watchTheme()

	// Keep the interface in step with the core: every accepted transition is
	// pushed to the panel rather than polled for.
	s.state.Observe(func(c appstate.Change) {
		s.popup.Emit("state.changed", s.currentStateView())
	})
	s.startDetection()

	hotkeyLabel, _ := s.hotkeyInfo()
	s.log.Info("shell.started", logx.F("version", Version, "hotkey", hotkeyLabel))
	win.RunMessageLoop()
	return nil
}

// createHostWindow builds the invisible window that owns the tray icon and
// receives WM_HOTKEY. Keeping it separate from the popup means the hotkey keeps
// working no matter what the popup is doing.
func (s *Shell) createHostWindow() error {
	host, err := win.NewWindow(win.Options{
		ClassName:   "VelaHost",
		Title:       "Vela",
		MessageOnly: true,
		Proc:        s.hostProc,
	})
	if err != nil {
		return fmt.Errorf("create host window: %w", err)
	}
	s.host = host
	win.SetDispatchTarget(host.Hwnd)

	icon, err := s.loadIcon()
	if err != nil {
		s.log.Warn("shell.icon_unavailable", logx.F("error", err.Error()))
	}
	s.icon = icon

	tray, err := win.NewTrayIcon(host.Hwnd, 1, icon, "Vela")
	if err != nil {
		return fmt.Errorf("create tray icon: %w", err)
	}
	s.tray = tray
	return nil
}

// loadIcon renders the brand mark to a cached .ico and loads it. Regenerating
// is cheap and keeps the executable free of binary art assets.
func (s *Shell) loadIcon() (win.HICON, error) {
	cacheDir, err := paths.Cache()
	if err != nil {
		return 0, err
	}
	icoPath := filepath.Join(cacheDir, "vela.ico")
	if _, err := os.Stat(icoPath); err != nil {
		data, err := brand.ICO()
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(icoPath, data, 0o644); err != nil {
			return 0, err
		}
	}
	return win.LoadIconFromFile(icoPath, 0)
}

func (s *Shell) createPopup() error {
	cacheDir, err := paths.Cache()
	if err != nil {
		return err
	}
	popup, err := ui.New(ui.Options{
		Width:      720,
		Height:     232,
		URL:        s.server.URL("index.html"),
		Acrylic:    true,
		HideOnBlur: s.cfg.Get().HideOnBlur,
		DataPath:   filepath.Join(cacheDir, "webview"),
		Handler:    s.handleCall,
		Log:        s.log,
	})
	if err != nil {
		return fmt.Errorf("create popup: %w", err)
	}
	s.popup = popup
	return nil
}

func (s *Shell) bindHotkey() {
	label := s.cfg.Get().Hotkey
	hk, err := win.ParseHotkey(label)
	if err != nil {
		s.log.Warn("hotkey.invalid", logx.F("hotkey", label, "error", err.Error()))
		hk, _ = win.ParseHotkey(config.Default().Hotkey)
		label = config.Default().Hotkey
	}
	bound := true
	if err := win.RegisterHotkey(s.host.Hwnd, hotkeyID, hk); err != nil {
		// Ctrl+Space is commonly claimed by IMEs and other launchers. Rather
		// than failing silently we record it and tell the user in the panel;
		// the tray icon still opens the assistant.
		bound = false
		s.log.Warn("hotkey.unavailable", logx.F("hotkey", label, "error", err.Error()))
	}
	s.mu.Lock()
	s.hotkeyOK = bound
	s.hotkeyLabel = label
	s.mu.Unlock()
}

func (s *Shell) hostProc(hwnd win.HWND, msg uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch msg {
	case win.WM_HOTKEY:
		if wparam == hotkeyID {
			s.popup.Toggle()
			if s.popup.Visible() {
				// Start warming while the user is still typing. Loading takes
				// about as long as writing a sentence, so on-demand costs
				// nothing in practice and costs nothing in memory when idle.
				go s.warmModel()
			}
			return 0, true
		}

	case win.WM_TRAYICON:
		switch uint32(lparam) {
		case win.WM_LBUTTONUP, win.WM_LBUTTONDBLCLK:
			s.popup.Toggle()
			return 0, true
		case win.WM_RBUTTONUP:
			s.showTrayMenu()
			return 0, true
		}

	case win.WM_DESTROY:
		win.Quit()
		return 0, true
	}
	return 0, false
}

func (s *Shell) showTrayMenu() {
	items := []win.MenuItem{
		{ID: menuOpen, Label: "Open Assistant"},
		win.Separator(),
		{ID: menuSettings, Label: "Settings"},
		{ID: menuModel, Label: "AI Model"},
		{ID: menuRules, Label: "Rules"},
		{ID: menuHistory, Label: "History"},
		{ID: menuDiagnostics, Label: "Diagnostics"},
		win.Separator(),
		{ID: menuQuit, Label: "Quit Vela"},
	}
	switch win.ShowContextMenu(s.host.Hwnd, items) {
	case menuOpen:
		s.openPanel("home")
	case menuSettings:
		s.openPanel("settings")
	case menuModel:
		s.openPanel("model")
	case menuRules:
		s.openPanel("rules")
	case menuHistory:
		s.openPanel("history")
	case menuDiagnostics:
		s.openPanel("diagnostics")
	case menuQuit:
		s.log.Info("shell.quit_requested", nil)
		win.Quit()
	}
}

func (s *Shell) openPanel(view string) {
	s.popup.Emit("panel.navigate", map[string]string{"view": view})
	s.popup.Show()
}

// startDetection profiles the hardware in the background. Startup must not wait
// on WMI, so the panel opens immediately and fills in when the answer arrives.
func (s *Shell) startDetection() {
	if err := s.state.To(appstate.DetectingHW, "Reading your hardware"); err != nil {
		s.log.Warn("state.transition_rejected", logx.F("error", err.Error()))
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		modelDir, err := paths.Models()
		if err != nil {
			modelDir = ""
		}
		started := time.Now()
		profile := hardware.Detect(ctx, modelDir)
		capab := hardware.Classify(profile, s.cfg.Get().Model.LowMemoryMode)

		s.mu.Lock()
		s.profile, s.capab, s.detected = profile, capab, true
		s.mu.Unlock()

		gpuModel := ""
		if g, ok := profile.BestGPU(); ok {
			gpuModel = g.Model
		}
		s.log.Info("hardware.detected", logx.F(
			"duration_ms", time.Since(started).Milliseconds(),
			"cpu", profile.CPU.Model,
			"physical_cores", profile.CPU.PhysCores,
			"total_ram", profile.Memory.Total,
			"available_ram", profile.Memory.Available,
			"gpu", gpuModel,
			"usable_vram", profile.UsableVRAM(),
			"tier", string(capab.Tier),
			"gpu_acceleration", capab.GPUAcceleration,
			"warnings", len(profile.Warnings),
		))

		s.popup.Emit("hardware.ready", s.capabilityView())
		// The hardware verdict is what model selection is built on, so the
		// planner only runs once it exists.
		s.planModel()
	}()
}

func (s *Shell) openLogsFolder() error {
	dir, err := paths.Logs()
	if err != nil {
		return err
	}
	// A fixed, application-owned directory: no user input reaches this call.
	return exec.Command("explorer.exe", dir).Start()
}

// rebindHotkey validates and swaps the global shortcut, restoring the previous
// binding if the new one is refused by Windows.
func (s *Shell) rebindHotkey(label string) error {
	hk, err := win.ParseHotkey(label)
	if err != nil {
		return fmt.Errorf("%s isn't a shortcut Vela understands", label)
	}
	win.UnregisterHotkey(s.host.Hwnd, hotkeyID)
	if err := win.RegisterHotkey(s.host.Hwnd, hotkeyID, hk); err != nil {
		prevLabel, _ := s.hotkeyInfo()
		if old, perr := win.ParseHotkey(prevLabel); perr == nil {
			if rerr := win.RegisterHotkey(s.host.Hwnd, hotkeyID, old); rerr != nil {
				s.mu.Lock()
				s.hotkeyOK = false
				s.mu.Unlock()
			}
		}
		s.log.Warn("hotkey.rebind_refused", logx.F("hotkey", label))
		return fmt.Errorf("%s is already taken by another application", label)
	}
	s.mu.Lock()
	s.hotkeyLabel = label
	s.hotkeyOK = true
	// A fresh binding is live by definition; the watcher will suspend it again
	// on the next poll if a game still owns the screen.
	s.hotkeySuspended = false
	s.mu.Unlock()
	s.log.Info("hotkey.rebound", logx.F("hotkey", label))
	return nil
}

// quitSoon ends the message loop from the UI thread, whichever goroutine asked.
func quitSoon() {
	win.PostDispatch(win.Quit)
}

// fullscreenPollInterval is a compromise: fast enough that the shortcut is back
// moments after leaving a game, cheap enough to be invisible. Each poll is two
// window queries.
const fullscreenPollInterval = 1500 * time.Millisecond

// watchFullscreen releases the global shortcut while a fullscreen application
// owns the screen, and takes it back afterwards.
//
// Windows hands a registered hotkey to whoever registered it and to nobody
// else. Holding Ctrl+Space during a game would therefore break that combination
// inside the game — and Ctrl+Space is sprint-jump in Minecraft, one of the very
// audiences this product is for. Vela steps aside instead.
func (s *Shell) watchFullscreen() {
	go func() {
		ticker := time.NewTicker(fullscreenPollInterval)
		defer ticker.Stop()
		for range ticker.C {
			fullscreen := win.ForegroundIsFullscreen()

			s.mu.RLock()
			suspended := s.hotkeySuspended
			s.mu.RUnlock()

			if fullscreen == suspended {
				continue
			}
			// Registering and unregistering must happen on the thread that
			// receives WM_HOTKEY.
			win.PostDispatch(func() { s.setHotkeySuspended(fullscreen) })
		}
	}()
}

func (s *Shell) setHotkeySuspended(suspend bool) {
	s.mu.Lock()
	if s.hotkeySuspended == suspend || !s.hotkeyOK {
		s.mu.Unlock()
		return
	}
	s.hotkeySuspended = suspend
	label := s.hotkeyLabel
	s.mu.Unlock()

	if suspend {
		win.UnregisterHotkey(s.host.Hwnd, hotkeyID)
		s.log.Info("hotkey.suspended", logx.F("reason", "fullscreen_app"))
		return
	}
	hk, err := win.ParseHotkey(label)
	if err != nil {
		return
	}
	if err := win.RegisterHotkey(s.host.Hwnd, hotkeyID, hk); err != nil {
		// Something else claimed it while we were standing aside. Say so rather
		// than leaving the user with a shortcut that silently does nothing.
		s.mu.Lock()
		s.hotkeyOK = false
		s.mu.Unlock()
		s.log.Warn("hotkey.reclaim_failed", logx.F("hotkey", label, "error", err.Error()))
		return
	}
	s.log.Info("hotkey.restored", nil)
}

// hotkeyInfo returns the current shortcut and whether it is actually bound.
// The fullscreen watcher runs on its own goroutine, so every reader of this
// state goes through the lock.
func (s *Shell) hotkeyInfo() (label string, bound bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hotkeyLabel, s.hotkeyOK
}

// effectiveTheme resolves what the panel should actually render as. The
// configured appearance wins; "system" defers to Windows, which is what a
// native-feeling utility does by default.
func (s *Shell) effectiveTheme() win.Theme {
	switch s.cfg.Get().Appearance {
	case config.AppearanceLight:
		return win.ThemeLight
	case config.AppearanceDark:
		return win.ThemeDark
	default:
		return win.SystemTheme()
	}
}

// watchTheme follows the Windows appearance while "system" is selected.
func (s *Shell) watchTheme() {
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		last := s.effectiveTheme()
		for range ticker.C {
			if next := s.effectiveTheme(); next != last {
				last = next
				win.PostDispatch(func() { s.popup.SetTheme(next) })
				s.log.Info("theme.changed", logx.F("theme", string(next)))
			}
		}
	}()
}

// shutdownModels stops the inference runtime and any transfer in flight.
func (s *Shell) shutdownModels() {
	if s.modelCancel != nil {
		s.modelCancel()
	}
	if s.models != nil {
		s.models.Shutdown()
	}
}
