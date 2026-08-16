//go:build windows

package shell

import (
	"context"
	"encoding/json"
	"fmt"

	"os"
	"path/filepath"
	"strings"

	"github.com/alexm/vela/internal/appstate"
	"github.com/alexm/vela/internal/config"
	"github.com/alexm/vela/internal/hardware"
	"github.com/alexm/vela/internal/logx"
	"github.com/alexm/vela/internal/model"
	"github.com/alexm/vela/internal/paths"
	"github.com/alexm/vela/internal/win"
)

// bootstrapView is everything the interface needs on first paint.
type bootstrapView struct {
	Version string `json:"version"`
	// Phase reports how much of the product is actually wired up, so the
	// interface can be honest about what it cannot do yet instead of
	// pretending.
	Phase       int             `json:"phase"`
	Hotkey      string          `json:"hotkey"`
	HotkeyBound bool            `json:"hotkey_bound"`
	Acrylic     bool            `json:"acrylic"`
	Theme       string          `json:"theme"`
	Locale      string          `json:"locale"`
	Language    string          `json:"language"`
	Settings    config.Config   `json:"settings"`
	State       stateView       `json:"state"`
	Capability  *capabilityView `json:"capability"`
	Model       model.Status    `json:"model"`
}

type stateView struct {
	State  string `json:"state"`
	Detail string `json:"detail"`
	Busy   bool   `json:"busy"`
}

// capabilityView is the user-facing summary of the hardware verdict: a plain
// label first, the technical reasoning available underneath.
type capabilityView struct {
	Tier            string   `json:"tier"`
	Label           string   `json:"label"`
	GPUAcceleration bool     `json:"gpu_acceleration"`
	MemoryPressure  bool     `json:"memory_pressure"`
	MemoryBudgetGB  float64  `json:"memory_budget_gb"`
	Threads         int      `json:"threads"`
	Reasons         []string `json:"reasons"`
	Blockers        []string `json:"blockers,omitempty"`

	CPU     string  `json:"cpu"`
	Cores   string  `json:"cores"`
	RAM     string  `json:"ram"`
	GPU     string  `json:"gpu"`
	VRAM    string  `json:"vram"`
	Storage string  `json:"storage"`
	OS      string  `json:"os"`
	Load    float64 `json:"cpu_load"`

	Warnings []string `json:"warnings,omitempty"`
}

const gib = 1 << 30

func (s *Shell) currentStateView() stateView {
	st, detail := s.state.State()
	return stateView{State: string(st), Detail: detail, Busy: st.Busy()}
}

func (s *Shell) capabilityView() *capabilityView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.detected {
		return nil
	}
	p, c := s.profile, s.capab

	gpuName, vram := "No compatible graphics detected", "—"
	if g, ok := p.BestGPU(); ok {
		gpuName = g.Model
		if g.VRAM > 0 {
			vram = fmt.Sprintf("%.0f GB", float64(g.VRAM)/gib)
		}
		if !g.Discrete {
			vram += " (shared)"
		}
	}

	return &capabilityView{
		Tier:            string(c.Tier),
		Label:           c.Tier.Label(),
		GPUAcceleration: c.GPUAcceleration,
		MemoryPressure:  c.MemoryPressure,
		MemoryBudgetGB:  round1(float64(c.MemoryBudget) / gib),
		Threads:         c.Threads,
		Reasons:         c.Reasons,
		Blockers:        c.Blockers,
		CPU:             p.CPU.Model,
		Cores:           fmt.Sprintf("%d cores / %d threads", p.CPU.PhysCores, p.CPU.LogCores),
		RAM: fmt.Sprintf("%.1f GB free of %.0f GB",
			float64(p.Memory.Available)/gib, float64(p.Memory.Total)/gib),
		GPU:      gpuName,
		VRAM:     vram,
		Storage:  fmt.Sprintf("%.0f GB free", float64(p.Storage.Free)/gib),
		OS:       fmt.Sprintf("%s (build %s)", p.OS.Name, p.OS.Build),
		Load:     round1(p.CPU.LoadPercent),
		Warnings: p.Warnings,
	}
}

func round1(f float64) float64 {
	return float64(int(f*10+0.5)) / 10
}

// handleCall is the single entry point for everything the interface asks of the
// core. Unknown methods are rejected rather than ignored.
func (s *Shell) handleCall(method string, params json.RawMessage) (any, error) {
	switch method {
	case "app.ready":
		// Mark the bridge live before replying, otherwise the reply itself
		// would be dropped as not-yet-ready.
		s.popup.MarkReady()
		hotkey, bound := s.hotkeyInfo()
		// Proof the whole chain came up: asset server, WebView2, stylesheet,
		// script and bridge. Nothing else confirms the interface is alive.
		s.log.Info("ui.ready", logx.F("acrylic", s.popup.Acrylic(), "theme", string(s.effectiveTheme()), "appearance", string(s.cfg.Get().Appearance)))
		return bootstrapView{
			Version:     Version,
			Phase:       1,
			Hotkey:      hotkey,
			HotkeyBound: bound,
			Acrylic:     s.popup.Acrylic(),
			Theme:       string(s.effectiveTheme()),
			Locale:      win.SystemLocale(),
			Language:    win.LanguageName(win.SystemLocale()),
			Settings:    s.settingsView(),
			State:       s.currentStateView(),
			Capability:  s.capabilityView(),
			Model:       s.modelStatus(),
		}, nil

	case "app.state":
		return s.currentStateView(), nil

	case "app.capability":
		return s.capabilityView(), nil

	case "settings.get":
		return s.settingsView(), nil

	case "settings.update":
		return s.updateSettings(params)

	case "diagnostics.info":
		return s.diagnostics()

	case "diagnostics.open_logs":
		if err := s.openLogsFolder(); err != nil {
			return nil, fmt.Errorf("couldn't open the logs folder: %w", err)
		}
		return map[string]bool{"ok": true}, nil

	case "panel.busy":
		var body struct {
			Busy bool `json:"busy"`
		}
		_ = json.Unmarshal(params, &body)
		s.popup.SetBusy(body.Busy)
		return nil, nil

	case "model.status":
		return s.modelStatus(), nil

	case "model.install":
		// The user has just approved a download that is measured in gigabytes.
		// Nothing before this point fetches anything.
		s.log.Info("model.install_approved", logx.F("size", s.modelStatus().SizeBytes))
		go s.installModel()
		return map[string]bool{"started": true}, nil

	case "model.cancel":
		if s.models != nil {
			s.models.Cancel()
		}
		return map[string]bool{"cancelled": true}, nil

	case "model.unload":
		if s.models != nil {
			s.models.Unload("requested from the panel")
		}
		return s.modelStatus(), nil

	case "model.retry":
		go func() {
			s.planModel()
			s.installModel()
		}()
		return map[string]bool{"started": true}, nil

	case "app.create_shortcut":
		return s.createShortcuts()

	case "plan.confirm":
		var body struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(params, &body); err != nil {
			return nil, fmt.Errorf("malformed request")
		}
		return s.confirmPlan(body.Token)

	case "plan.cancel":
		return s.cancelPlan(), nil

	case "result.open":
		var body struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(params, &body); err != nil {
			return nil, fmt.Errorf("malformed request")
		}
		if err := s.revealPath(body.Path); err != nil {
			return nil, err
		}
		return map[string]bool{"opened": true}, nil

	case "result.copy":
		var body struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(params, &body); err != nil {
			return nil, fmt.Errorf("malformed request")
		}
		if err := s.copyPath(body.Path); err != nil {
			return nil, err
		}
		return map[string]bool{"copied": true}, nil

	case "request.submit":
		return s.submitRequest(params)

	case "app.quit":
		s.log.Info("shell.quit_requested", logx.F("source", "panel"))
		s.popup.Hide()
		quitSoon()
		return nil, nil
	}
	return nil, fmt.Errorf("unknown method %q", method)
}

func (s *Shell) updateSettings(params json.RawMessage) (any, error) {
	var patch struct {
		Hotkey        *string `json:"hotkey"`
		Appearance    *string `json:"appearance"`
		ReduceMotion  *bool   `json:"reduce_motion"`
		HighContrast  *bool   `json:"high_contrast"`
		HideOnBlur    *bool   `json:"hide_on_blur"`
		KeepLoaded    *bool   `json:"keep_loaded"`
		LowMemory     *bool   `json:"low_memory_mode"`
		GPUOffload    *bool   `json:"gpu_offload"`
		LaunchStartup *bool   `json:"launch_on_startup"`
		StoreHistory  *bool   `json:"store_history"`
		RememberPref  *bool   `json:"remember_preferences"`
	}
	if err := json.Unmarshal(params, &patch); err != nil {
		return nil, fmt.Errorf("malformed settings update")
	}

	// A hotkey the system will not grant must be rejected before it is saved,
	// or the user loses the only way to open the assistant.
	if patch.Hotkey != nil && *patch.Hotkey != s.cfg.Get().Hotkey {
		if err := s.rebindHotkey(*patch.Hotkey); err != nil {
			return nil, err
		}
	}

	// The registry is the source of truth for autostart, so it is written first:
	// a saved setting the system does not honour would be a lie in the panel.
	if patch.LaunchStartup != nil {
		if err := win.SetLaunchOnStartup(*patch.LaunchStartup); err != nil {
			return nil, err
		}
	}

	cfg, err := s.cfg.Update(func(c *config.Config) {
		if patch.Hotkey != nil {
			c.Hotkey = *patch.Hotkey
		}
		if patch.Appearance != nil {
			c.Appearance = config.Appearance(*patch.Appearance)
		}
		if patch.ReduceMotion != nil {
			c.ReduceMotion = *patch.ReduceMotion
		}
		if patch.HighContrast != nil {
			c.HighContrast = *patch.HighContrast
		}
		if patch.HideOnBlur != nil {
			c.HideOnBlur = *patch.HideOnBlur
		}
		if patch.KeepLoaded != nil {
			c.Model.KeepLoaded = *patch.KeepLoaded
		}
		if patch.LowMemory != nil {
			c.Model.LowMemoryMode = *patch.LowMemory
		}
		if patch.GPUOffload != nil {
			c.Model.GPUOffload = *patch.GPUOffload
		}
		if patch.LaunchStartup != nil {
			c.LaunchOnStartup = *patch.LaunchStartup
		}
		if patch.StoreHistory != nil {
			c.Privacy.StoreHistory = *patch.StoreHistory
		}
		if patch.RememberPref != nil {
			c.Privacy.RememberPreferences = *patch.RememberPref
		}
	})
	if err != nil {
		return nil, fmt.Errorf("couldn't save your settings: %w", err)
	}

	// Low-memory mode changes the verdict, so recompute it rather than showing
	// a stale tier.
	if patch.LowMemory != nil {
		s.mu.Lock()
		if s.detected {
			s.capab = hardware.Classify(s.profile, cfg.Model.LowMemoryMode)
		}
		s.mu.Unlock()
	}
	if patch.HideOnBlur != nil {
		s.popup.SetHideOnBlur(cfg.HideOnBlur)
	}
	if patch.Appearance != nil {
		s.popup.SetTheme(s.effectiveTheme())
	}
	if s.models != nil && (patch.KeepLoaded != nil || patch.GPUOffload != nil || patch.LowMemory != nil) {
		s.models.UpdateSettings(modelSettings(cfg))
	}
	s.log.Info("settings.updated", nil)
	return cfg, nil
}

type diagnosticsView struct {
	Version    string          `json:"version"`
	LogDir     string          `json:"log_dir"`
	DataDir    string          `json:"data_dir"`
	Hotkey     string          `json:"hotkey"`
	HotkeyOK   bool            `json:"hotkey_bound"`
	Acrylic    bool            `json:"acrylic"`
	State      stateView       `json:"state"`
	Capability *capabilityView `json:"capability"`
	Repairs    []string        `json:"repairs,omitempty"`
}

func (s *Shell) diagnostics() (any, error) {
	logDir, _ := paths.Logs()
	dataDir, _ := paths.Root()
	hotkey, bound := s.hotkeyInfo()
	return diagnosticsView{
		Version:    Version,
		LogDir:     logDir,
		DataDir:    dataDir,
		Hotkey:     hotkey,
		HotkeyOK:   bound,
		Acrylic:    s.popup.Acrylic(),
		State:      s.currentStateView(),
		Capability: s.capabilityView(),
		Repairs:    s.cfg.Repairs,
	}, nil
}

// submitRequest is the seam the understanding pipeline plugs into.
//
// Until the local model runtime lands, this reports honestly that it cannot
// interpret the request. Claiming otherwise would be exactly the "success
// without verification" the specification forbids.
func (s *Shell) submitRequest(params json.RawMessage) (any, error) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(params, &body); err != nil {
		return nil, fmt.Errorf("malformed request")
	}
	// The request text is deliberately not logged: it is the user's own words.
	s.log.Info("request.received", logx.F("length", len(body.Text)))

	st, _ := s.state.State()
	if st == appstate.DetectingHW {
		return map[string]any{
			"status":  "unavailable",
			"title":   "Still getting ready",
			"message": "Vela is still reading your hardware. Try again in a moment.",
		}, nil
	}

	status := s.modelStatus()
	switch status.Stage {
	case model.StageBlocked:
		return map[string]any{
			"status":  "error",
			"title":   "Local AI unavailable",
			"message": status.Message,
		}, nil
	case model.StageNeedApproval:
		return map[string]any{
			"status":  "unavailable",
			"title":   "The local AI is not set up yet",
			"message": "Vela needs to download " + status.Model + " (" + describeModelSize(status.SizeBytes) + ") before it can understand requests.",
			"action":  "setup_model",
		}, nil
	case model.StageDownloading, model.StageVerifying, model.StageLoading:
		return map[string]any{
			"status":  "unavailable",
			"title":   "Still getting ready",
			"message": status.Detail + ". Try again in a moment.",
		}, nil
	}

	// The runtime is up: understand the request for real.
	return s.understand(context.Background(), body.Text)
}

// createShortcuts puts Vela on the Desktop and in the Start Menu.
//
// The executable is portable — one file, no installer — which is convenient
// until the user wants to find it again. A shortcut is the difference between
// a downloaded binary and something that feels installed.
func (s *Shell) createShortcuts() (any, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("could not locate the application")
	}
	cacheDir, _ := paths.Cache()
	icon := filepath.Join(cacheDir, "vela.ico")

	var made []string
	var failures []string

	if desktop, err := win.DesktopPath(); err == nil {
		link := filepath.Join(desktop, "Vela.lnk")
		if err := win.CreateShortcut(link, exe, "Vela — local AI assistant", icon); err != nil {
			failures = append(failures, "Desktop: "+err.Error())
		} else {
			made = append(made, "Desktop")
		}
	}
	if startMenu, err := win.StartMenuPath(); err == nil {
		link := filepath.Join(startMenu, "Vela.lnk")
		if err := win.CreateShortcut(link, exe, "Vela — local AI assistant", icon); err != nil {
			failures = append(failures, "Start Menu: "+err.Error())
		} else {
			made = append(made, "Start Menu")
		}
	}

	if len(made) == 0 {
		return nil, fmt.Errorf("no shortcut could be created: %s", strings.Join(failures, "; "))
	}
	s.log.Info("shortcuts.created", logx.F("places", made))
	return map[string]any{"created": made, "failed": failures}, nil
}

// settingsView reports the saved settings with autostart corrected against
// reality.
//
// The registry can change behind Vela's back: another tool, a cleanup utility,
// or the user editing it directly. Showing the saved value would then be wrong
// in exactly the way a settings screen must never be.
func (s *Shell) settingsView() config.Config {
	cfg := s.cfg.Get()
	cfg.LaunchOnStartup = win.LaunchesOnStartup()
	return cfg
}
