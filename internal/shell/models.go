//go:build windows

package shell

import (
	"context"
	"fmt"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/alexm/vela/internal/appstate"
	"github.com/alexm/vela/internal/config"
	"github.com/alexm/vela/internal/logx"
	"github.com/alexm/vela/internal/model"
	"github.com/alexm/vela/internal/paths"
)

// freeSpace reports the free bytes on the volume holding dir. The downloader
// uses it to refuse a transfer that could not possibly finish.
func freeSpace(dir string) (uint64, error) {
	usage, err := disk.Usage(dir)
	if err != nil {
		return 0, err
	}
	return usage.Free, nil
}

// startModelManager builds the manager and connects its lifecycle to the
// application state machine and the panel.
func (s *Shell) startModelManager() error {
	modelDir, err := paths.Models()
	if err != nil {
		return err
	}
	runtimeDir, err := paths.Runtime()
	if err != nil {
		return err
	}

	cfg := s.cfg.Get()
	mgr := model.NewManager(
		model.Paths{Models: modelDir, Runtime: runtimeDir},
		modelSettings(cfg),
		func(event string, fields map[string]any) { s.log.Info(event, fields) },
	)
	mgr.OnStatus(s.onModelStatus)
	// A previous run that was force-killed leaves its inference server behind,
	// holding the graphics card. Clear it before starting a new one.
	mgr.KillOrphanedRuntime()

	// A key in the environment switches Vela to the cloud and frees the graphics
	// card for whatever else needs it. Local remains the default: with no key
	// set, nothing changes and nothing leaves the PC.
	switch {
	case func() bool {
		c, ok := model.NewGroq("")
		if ok {
			mgr.UseCloud(c, "groq "+c.Model)
		}
		return ok
	}():
	case func() bool {
		c, ok := model.NewAnthropic("")
		if ok {
			mgr.UseCloud(c, "anthropic "+c.Model)
		}
		return ok
	}():
	}
	s.models = mgr

	ctx, cancel := context.WithCancel(context.Background())
	s.modelCancel = cancel
	go mgr.WatchIdle(ctx)
	return nil
}

func modelSettings(cfg config.Config) model.Settings {
	return model.Settings{
		KeepLoaded:        cfg.Model.KeepLoaded,
		AutoUnloadMinutes: cfg.Model.AutoUnloadMinutes,
		GPUOffload:        cfg.Model.GPUOffload,
	}
}

// onModelStatus mirrors the model lifecycle into the application state machine
// and pushes it to the panel.
//
// The mapping is explicit rather than incidental: the state machine is what the
// rest of the product reasons about, and letting it drift from what the model
// is actually doing is how an interface ends up lying.
func (s *Shell) onModelStatus(st model.Status) {
	var next appstate.State
	switch st.Stage {
	case model.StageSelecting:
		next = appstate.SelectingModel
	case model.StageNeedApproval:
		// Still selecting as far as the machine is concerned: nothing has been
		// downloaded and the user has not agreed to anything.
		next = appstate.SelectingModel
	case model.StageDownloading:
		next = appstate.DownloadingModel
	case model.StageVerifying:
		next = appstate.VerifyingModel
	case model.StageLoading:
		next = appstate.LoadingModel
	case model.StageReady:
		next = appstate.Ready
	case model.StageFailed, model.StageBlocked:
		next = appstate.Failed
	default:
		next = ""
	}

	if next != "" {
		if err := s.state.To(next, st.Detail); err != nil {
			s.log.Debug("state.transition_skipped",
				logx.F("to", string(next), "error", err.Error()))
		}
	}
	s.popup.Emit("model.status", st)
}

// planModel chooses a model once the hardware is known.
func (s *Shell) planModel() {
	s.mu.RLock()
	cap, profile, ready := s.capab, s.profile, s.detected
	s.mu.RUnlock()
	if !ready || s.models == nil {
		return
	}

	// Planning only. The weights are not loaded here: holding several gigabytes
	// and the graphics card for an assistant nobody has opened yet is the
	// opposite of living quietly in the background.
	s.models.Plan(cap, profile)
}

// loadModel starts the runtime, reporting honestly if it cannot.
func (s *Shell) loadModel() {
	s.mu.RLock()
	cap := s.capab
	s.mu.RUnlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := s.models.Load(ctx, cap); err != nil {
		s.log.Error("model.load_failed", err, nil)
	}
}

// installModel downloads what the user approved, then loads it.
func (s *Shell) installModel() {
	s.mu.RLock()
	cap := s.capab
	s.mu.RUnlock()

	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.installCancel = cancel
	s.mu.Unlock()
	defer cancel()

	// The panel must stay put while a multi-gigabyte download is running.
	s.popup.SetBusy(true)
	defer s.popup.SetBusy(false)

	if err := s.models.Install(ctx, freeSpace); err != nil {
		s.log.Error("model.install_failed", err, nil)
		return
	}
	if err := s.models.Load(ctx, cap); err != nil {
		s.log.Error("model.load_failed", err, nil)
	}
}

// modelStatusView is what the panel receives.
func (s *Shell) modelStatus() model.Status {
	if s.models == nil {
		return model.Status{Stage: model.StageIdle, Detail: "Starting"}
	}
	return s.models.Status()
}

// describeModelSize renders a download size the way the approval prompt shows
// it.
func describeModelSize(bytes int64) string {
	const gb = 1 << 30
	if bytes <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1f GB", float64(bytes)/gb)
}

// warmModel loads the weights in the background when the panel opens.
//
// The alternative is loading at startup and holding the graphics card for
// hours, which on a machine with one card and another application is simply
// rude. Opening the panel is the earliest honest signal that the model is about
// to be needed.
func (s *Shell) warmModel() {
	if s.models == nil {
		return
	}
	// StageLoading is what planning leaves behind for weights already on disk:
	// "ready to load", not "loading". Treating it as in-flight was why pressing
	// the hotkey warmed nothing at all.
	st := s.models.Status()
	if st.Loaded || !st.Installed {
		return
	}

	s.mu.RLock()
	cap := s.capab
	ready := s.detected
	s.mu.RUnlock()
	if !ready {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := s.models.Load(ctx, cap); err != nil {
		s.log.Debug("model.warm_failed", logx.F("error", err.Error()))
	}
}
