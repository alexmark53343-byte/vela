package model

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/alexm/vela/internal/fetch"
	"github.com/alexm/vela/internal/hardware"
)

// Stage is where the manager is in getting the local AI ready. It maps onto the
// application state machine, but is owned here because the model lifecycle
// continues whether or not the panel is open.
type Stage string

const (
	StageIdle         Stage = "idle"
	StageSelecting    Stage = "selecting"
	StageNeedApproval Stage = "needs_approval"
	StageDownloading  Stage = "downloading"
	StageVerifying    Stage = "verifying"
	StageLoading      Stage = "loading"
	StageReady        Stage = "ready"
	StageFailed       Stage = "failed"
	StageBlocked      Stage = "blocked"
)

// Status is the manager's public state, safe to hand to the interface.
type Status struct {
	Stage Stage `json:"stage"`
	// Model and Tier describe the selection in user-facing words.
	Model string `json:"model"`
	Tier  string `json:"tier"`
	// Detail is a sentence the panel can show verbatim.
	Detail string `json:"detail"`
	// Message carries a failure or a blocker in plain language.
	Message string `json:"message,omitempty"`
	// SizeBytes is what the user is being asked to download.
	SizeBytes int64 `json:"size_bytes"`
	// Source is where it comes from, which the approval prompt must state.
	Source   string          `json:"source,omitempty"`
	Progress *fetch.Progress `json:"progress,omitempty"`
	// GPU reports whether the acceleration path was taken.
	GPU bool `json:"gpu"`
	// GPULayers and TotalLayers say how much of the model the card can hold,
	// so the panel can promise partial acceleration rather than full.
	GPULayers   int `json:"gpu_layers"`
	TotalLayers int `json:"total_layers"`
	// Loaded reports whether the weights are resident right now.
	Loaded bool `json:"loaded"`
	// Installed means the weights are already on disk. The panel uses it to
	// stop describing a model it already has in the language of a download.
	Installed bool `json:"installed"`
	// Reasons explains the selection for advanced users.
	Reasons []string `json:"reasons,omitempty"`
}

// Paths tells the manager where things live.
type Paths struct {
	Models  string
	Runtime string
}

// Settings are the user preferences the manager honours.
type Settings struct {
	KeepLoaded        bool
	AutoUnloadMinutes int
	GPUOffload        bool
}

// Manager owns model selection, installation and the runtime process.
type Manager struct {
	paths Paths
	log   func(event string, fields map[string]any)

	// loadMu serialises starting the runtime. The hotkey warms the model while
	// the user is still typing and the request that follows needs it loaded:
	// without this, those two paths race and start two inference servers, which
	// on a machine with one graphics card is worse than never warming at all.
	loadMu sync.Mutex

	mu        sync.RWMutex
	status    Status
	selection Selection
	settings  Settings
	server    *Server
	client    *Client
	// cancel stops an in-flight download.
	cancel context.CancelFunc
	// lastUsed drives the idle unload.
	lastUsed time.Time
	// attempted records models that already failed to load, so the fallback
	// walks downwards instead of retrying the same failure forever.
	attempted map[string]bool
	// usableVRAM is what the plan was sized against.
	usableVRAM uint64
	// cloud, when set, answers instead of the local runtime.
	cloud Backend

	onStatus func(Status)
}

// NewManager builds a manager. Nothing is downloaded or started until Prepare.
func NewManager(paths Paths, settings Settings, log func(string, map[string]any)) *Manager {
	if log == nil {
		log = func(string, map[string]any) {}
	}
	return &Manager{
		paths:     paths,
		settings:  settings,
		log:       log,
		attempted: map[string]bool{},
		status:    Status{Stage: StageIdle, Detail: "Waiting for hardware detection"},
	}
}

// OnStatus registers a callback fired on every status change.
func (m *Manager) OnStatus(fn func(Status)) { m.onStatus = fn }

// Status returns the current state.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

func (m *Manager) setStatus(mutate func(*Status)) {
	m.mu.Lock()
	mutate(&m.status)
	snapshot := m.status
	fn := m.onStatus
	m.mu.Unlock()
	if fn != nil {
		fn(snapshot)
	}
}

// ModelPath is where the chosen weights live once installed.
func (m *Manager) ModelPath(mdl Model) string {
	return filepath.Join(m.paths.Models, mdl.File)
}

// runtimeDir is where a runtime build is unpacked.
func (m *Manager) runtimeDir(rt Runtime) string {
	return filepath.Join(m.paths.Runtime, rt.ID+"-"+rt.Build)
}

// Plan chooses a model for this machine and reports what it would cost.
//
// It never downloads. Installing anything is a consequential action and the
// specification requires the user to approve it, so the decision and the act
// are deliberately separate calls.
func (m *Manager) Plan(cap hardware.Capability, profile hardware.Profile) Status {
	m.setStatus(func(s *Status) {
		s.Stage = StageSelecting
		s.Detail = "Choosing the right AI for this PC"
	})

	sel := Select(cap, profile)
	sel, haveInstalled := m.preferInstalled(sel)
	m.mu.Lock()
	m.selection = sel
	m.usableVRAM = profile.UsableVRAM()
	m.mu.Unlock()

	// An installed model outranks a blocked verdict too: whatever the tiering
	// thinks of this machine, the weights are here and they can be tried.
	if haveInstalled {
		sel.Blocked = ""
	}

	if sel.Blocked != "" {
		m.setStatus(func(s *Status) {
			s.Stage = StageBlocked
			s.Message = sel.Blocked
			s.Detail = "Local AI unavailable"
		})
		m.log("model.blocked", map[string]any{"reason": sel.Blocked})
		return m.Status()
	}

	installed := m.installed(sel)
	m.setStatus(func(s *Status) {
		s.Model = sel.Model.Name
		s.Tier = string(sel.Model.Tier)
		s.SizeBytes = sel.Model.Bytes + sel.Runtime.Bytes
		s.Source = sel.Model.SourceLabel()
		s.GPU = sel.Runtime.GPU
		s.TotalLayers = sel.Model.Layers
		s.GPULayers = 0
		if sel.Runtime.GPU {
			s.GPULayers = sel.Model.GPULayers(profile.UsableVRAM())
		}
		s.Reasons = sel.Reasons
		s.Message = ""
		s.Installed = installed
		if installed {
			// Nothing is going to be fetched, so the size and the source have no
			// business being on screen: together they read as a download offer.
			s.SizeBytes = 0
			s.Source = ""
			s.Stage = StageLoading
			s.Detail = sel.Model.Name + " is installed"
		} else {
			s.Stage = StageNeedApproval
			s.Detail = fmt.Sprintf("%s · %.1f GB download", sel.Model.Name,
				float64(s.SizeBytes)/gib)
		}
	})
	m.log("model.selected", map[string]any{
		"model": sel.Model.ID, "runtime": sel.Runtime.ID,
		"downgraded": sel.Downgraded, "installed": installed,
	})
	return m.Status()
}

// installed reports whether both the weights and the runtime are already on
// disk. It checks for presence only; the digest is verified at download time
// and again if a load fails.
func (m *Manager) installed(sel Selection) bool {
	if _, err := os.Stat(m.ModelPath(sel.Model)); err != nil {
		return false
	}
	if _, err := FindServer(m.runtimeDir(sel.Runtime)); err != nil {
		return false
	}
	return true
}

// Selection returns the current plan.
func (m *Manager) Selection() Selection {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.selection
}

// ErrNotApproved means Install was called without a plan the user agreed to.
var ErrNotApproved = errors.New("no approved model plan")

// Install downloads and verifies the runtime and the weights.
//
// This is the only place bytes are fetched, and it only runs once the user has
// said yes to the plan Plan produced.
func (m *Manager) Install(ctx context.Context, freeSpace func(string) (uint64, error)) error {
	sel := m.Selection()
	if sel.Model.ID == "" {
		return ErrNotApproved
	}

	ctx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	m.cancel = cancel
	m.mu.Unlock()
	defer cancel()

	// The runtime first: it is small, and a failure there should not come after
	// a multi-gigabyte model download.
	if _, err := FindServer(m.runtimeDir(sel.Runtime)); err != nil {
		if err := m.installRuntime(ctx, sel.Runtime, freeSpace); err != nil {
			m.fail("Couldn't install the AI runtime", err)
			return err
		}
	}

	modelPath := m.ModelPath(sel.Model)
	if _, err := os.Stat(modelPath); err != nil {
		m.setStatus(func(s *Status) {
			s.Stage = StageDownloading
			s.Detail = "Downloading " + sel.Model.Name
		})
		err := fetch.Download(ctx, fetch.Request{
			URL:       sel.Model.URL(),
			Dest:      modelPath,
			SHA256:    sel.Model.SHA256,
			Bytes:     sel.Model.Bytes,
			UserAgent: "Vela/0.2 (local assistant)",
			OnProgress: func(p fetch.Progress) {
				progress := p
				m.setStatus(func(s *Status) { s.Progress = &progress })
			},
		}, freeSpace)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				m.setStatus(func(s *Status) {
					s.Stage = StageNeedApproval
					s.Detail = "Download paused"
					s.Progress = nil
				})
				return err
			}
			m.fail("Couldn't download the AI model", err)
			return err
		}
	}

	m.setStatus(func(s *Status) {
		s.Stage = StageVerifying
		s.Detail = "Verifying the AI model"
		s.Progress = nil
	})
	ok, err := fetch.Verify(modelPath, sel.Model.SHA256)
	if err != nil || !ok {
		// A file that is present but wrong is worse than a missing one: remove
		// it so the next attempt is a clean download rather than a repeat of
		// the same corruption.
		os.Remove(modelPath)
		verr := fmt.Errorf("the downloaded model did not match its checksum")
		m.fail("The AI model failed verification", verr)
		return verr
	}

	m.log("model.installed", map[string]any{"model": sel.Model.ID})
	return nil
}

func (m *Manager) installRuntime(ctx context.Context, rt Runtime, freeSpace func(string) (uint64, error)) error {
	m.setStatus(func(s *Status) {
		s.Stage = StageDownloading
		s.Detail = "Installing the AI runtime"
	})

	archive := filepath.Join(m.paths.Runtime, rt.ID+"-"+rt.Build+".zip")
	if err := fetch.Download(ctx, fetch.Request{
		URL:       rt.URL,
		Dest:      archive,
		SHA256:    rt.SHA256,
		Bytes:     rt.Bytes,
		UserAgent: "Vela/0.2 (local assistant)",
		OnProgress: func(p fetch.Progress) {
			progress := p
			m.setStatus(func(s *Status) { s.Progress = &progress })
		},
	}, freeSpace); err != nil {
		return err
	}

	if err := Extract(archive, m.runtimeDir(rt)); err != nil {
		return err
	}
	// The archive has served its purpose; keeping a few dozen megabytes of it
	// around helps nobody.
	os.Remove(archive)

	if _, err := FindServer(m.runtimeDir(rt)); err != nil {
		return err
	}
	m.log("runtime.installed", map[string]any{"runtime": rt.ID, "build": rt.Build})
	return nil
}

// Cancel stops an in-flight download. The partial file is kept for resuming.
func (m *Manager) Cancel() {
	m.mu.Lock()
	cancel := m.cancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Manager) fail(headline string, err error) {
	m.setStatus(func(s *Status) {
		s.Stage = StageFailed
		s.Detail = headline
		s.Message = err.Error()
		s.Progress = nil
	})
	m.log("model.failed", map[string]any{"headline": headline, "error": err.Error()})
}

// Load starts the runtime with the selected model, falling back to a smaller
// model when it will not load.
//
// A model that fails to load must never leave the user with nothing: the
// specification is explicit that Vela switches down and says so, rather than
// reporting an error and forgetting the request.
// Load starts the runtime. It is idempotent and safe to call concurrently: a
// caller arriving while another load is in flight waits for it and then finds
// the model already up, rather than starting a second one.
func (m *Manager) Load(ctx context.Context, cap hardware.Capability) error {
	m.loadMu.Lock()
	defer m.loadMu.Unlock()

	m.mu.RLock()
	srv, cloud := m.server, m.cloud
	m.mu.RUnlock()
	if cloud != nil {
		// Nothing to load: the answers are coming from the network.
		return nil
	}
	if srv != nil && srv.Ready() {
		return nil
	}
	return m.load(ctx, cap)
}

func (m *Manager) load(ctx context.Context, cap hardware.Capability) error {
	for {
		sel := m.Selection()
		if sel.Model.ID == "" {
			return ErrNotApproved
		}

		m.setStatus(func(s *Status) {
			s.Stage = StageLoading
			s.Detail = "Preparing " + sel.Model.Name
			s.Model = sel.Model.Name
		})

		err := m.startServer(ctx, sel, cap)
		if err == nil {
			m.mu.Lock()
			m.lastUsed = time.Now()
			m.mu.Unlock()
			m.setStatus(func(s *Status) {
				s.Stage = StageReady
				s.Detail = "AI ready"
				s.Message = ""
				s.Loaded = true
			})
			m.log("model.loaded", map[string]any{"model": sel.Model.ID, "gpu": sel.Runtime.GPU})
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		m.mu.Lock()
		m.attempted[sel.Model.ID] = true
		m.mu.Unlock()
		m.log("model.load_failed", map[string]any{"model": sel.Model.ID, "error": err.Error()})

		// Fall back only to weights already on this PC. Answering a failed load
		// with "now download another eight gigabytes" is not a fallback, it is a
		// second problem.
		smaller, ok := m.installedFallback(sel.Model)
		if !ok {
			m.fail("Your AI model couldn't start", err)
			return err
		}

		m.mu.Lock()
		m.selection.Model = smaller
		m.mu.Unlock()
		m.setStatus(func(s *Status) {
			s.Message = "Your AI model couldn't start. Switched to " + smaller.Name + "."
		})
		m.log("model.fallback", map[string]any{"to": smaller.ID})
	}
}

func (m *Manager) alreadyAttempted(id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.attempted[id]
}

func (m *Manager) startServer(ctx context.Context, sel Selection, cap hardware.Capability) error {
	exe, err := FindServer(m.runtimeDir(sel.Runtime))
	if err != nil {
		return err
	}

	m.mu.RLock()
	gpuAllowed := m.settings.GPUOffload
	m.mu.RUnlock()
	// Hand the fitting to llama.cpp unless the user asked for processor-only.
	gpuAuto := sel.Runtime.GPU && gpuAllowed && cap.GPUAcceleration

	srv := NewServer(exe, m.ModelPath(sel.Model), ServerOptions{
		Context:   sel.Model.Context,
		Threads:   cap.Threads,
		GPUAuto:   gpuAuto,
		GPULayers: 0,
	})
	if err := srv.Start(ctx); err != nil {
		srv.Stop()
		return err
	}

	if srv.cmd != nil && srv.cmd.Process != nil {
		m.recordRuntimePID(srv.cmd.Process.Pid)
	}

	m.mu.Lock()
	old := m.server
	m.server = srv
	m.client = NewClient(srv.BaseURL())
	m.mu.Unlock()
	if old != nil {
		old.Stop()
	}
	return nil
}

// Backend returns something that can answer, preferring the cloud only when it
// has been switched on and a key is present.
//
// Local stays the default. Nothing here downgrades the promise that Vela works
// without an account; the cloud path exists because the machine has one
// graphics card and sometimes another application needs it.
func (m *Manager) Backend(ctx context.Context, cap hardware.Capability) (Backend, error) {
	m.mu.RLock()
	cloud := m.cloud
	m.mu.RUnlock()
	if cloud != nil {
		return cloud, nil
	}
	return m.Client(ctx, cap)
}

// UseCloud switches the backend. Passing nil returns to the local runtime and
// frees the graphics card.
func (m *Manager) UseCloud(c Backend, name string) {
	m.mu.Lock()
	m.cloud = c
	m.mu.Unlock()
	if c != nil {
		// Switching away frees the graphics card, which is the whole reason the
		// option exists on a machine with one card and two applications.
		m.Unload("switched to the cloud backend")
		m.log("model.cloud_enabled", map[string]any{"backend": name})
	}
}

// Client returns the local inference client, loading the model if it was
// unloaded.
func (m *Manager) Client(ctx context.Context, cap hardware.Capability) (*Client, error) {
	m.mu.RLock()
	srv, client := m.server, m.client
	m.mu.RUnlock()

	if srv != nil && srv.Ready() && client != nil {
		m.mu.Lock()
		m.lastUsed = time.Now()
		m.mu.Unlock()
		return client, nil
	}
	if err := m.Load(ctx, cap); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.client, nil
}

// Unload stops the runtime and gives the memory back.
func (m *Manager) Unload(reason string) {
	m.mu.Lock()
	srv := m.server
	m.server, m.client = nil, nil
	m.mu.Unlock()

	// The flag is cleared unconditionally. Status must never claim that
	// several gigabytes are resident when they are not, whatever path got us
	// here.
	m.setStatus(func(s *Status) { s.Loaded = false })

	if srv == nil {
		return
	}
	srv.Stop()
	m.setStatus(func(s *Status) { s.Detail = "AI unloaded" })
	m.log("model.unloaded", map[string]any{"reason": reason})
}

// UpdateSettings applies changed preferences, unloading immediately if the user
// has just turned "keep loaded" off.
func (m *Manager) UpdateSettings(s Settings) {
	m.mu.Lock()
	m.settings = s
	m.mu.Unlock()
	if !s.KeepLoaded {
		m.Unload("keep-loaded disabled")
	}
}

// WatchIdle unloads the model after the configured idle period.
//
// Holding several gigabytes resident for a user who asks one question an hour
// is the difference between an assistant that lives quietly in the background
// and one they uninstall.
func (m *Manager) WatchIdle(ctx context.Context) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.RLock()
			settings := m.settings
			last := m.lastUsed
			loaded := m.server != nil
			m.mu.RUnlock()

			if !loaded || settings.AutoUnloadMinutes <= 0 {
				continue
			}
			idle := time.Since(last)
			if idle >= time.Duration(settings.AutoUnloadMinutes)*time.Minute {
				m.Unload(fmt.Sprintf("idle for %s", idle.Round(time.Minute)))
			}
		}
	}
}

// Shutdown stops everything the manager owns.
func (m *Manager) Shutdown() {
	m.Cancel()
	m.Unload("shutdown")
}

// InstalledModels returns the catalogue entries whose weights are on disk,
// largest first.
func (m *Manager) InstalledModels() []Model {
	var out []Model
	for i := len(Catalogue) - 1; i >= 0; i-- {
		if _, err := os.Stat(m.ModelPath(Catalogue[i])); err == nil {
			out = append(out, Catalogue[i])
		}
	}
	return out
}

// preferInstalled replaces a selection with a model the user already has.
//
// Vela runs one model. Once weights are on disk they are the answer, whatever
// the hardware verdict would have picked in the abstract: proposing a second
// multi-gigabyte download to a machine that already holds a working model is
// not a recommendation, it is a nuisance.
func (m *Manager) preferInstalled(sel Selection) (Selection, bool) {
	installed := m.InstalledModels()
	if len(installed) == 0 {
		return sel, false
	}
	for _, have := range installed {
		if have.ID == sel.Model.ID {
			return sel, true // already the chosen one
		}
	}
	best := installed[0]
	sel.Model = best
	sel.Downgraded = false
	sel.Reasons = append([]string{best.Name + " is already installed on this PC"}, sel.Reasons...)
	return sel, true
}

// installedFallback finds the next smaller model that is already on disk and
// has not already failed this session.
func (m *Manager) installedFallback(current Model) (Model, bool) {
	rank := -1
	for i := range Catalogue {
		if Catalogue[i].ID == current.ID {
			rank = i
			break
		}
	}
	if rank <= 0 {
		return Model{}, false
	}
	for i := rank - 1; i >= 0; i-- {
		candidate := Catalogue[i]
		if m.alreadyAttempted(candidate.ID) {
			continue
		}
		if _, err := os.Stat(m.ModelPath(candidate)); err == nil {
			return candidate, true
		}
	}
	return Model{}, false
}

// Address is where the local runtime is answering, or empty if it is not up.
//
// Nothing in the product needs this: the client is handed out ready-made. It
// exists so the runtime can be measured from outside the process, which is the
// only way to tell whether a change to the prompt actually helped.
func (m *Manager) Address() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.server == nil || !m.server.Ready() {
		return ""
	}
	return m.server.BaseURL()
}
