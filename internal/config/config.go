// Package config persists user settings.
//
// Defaults are chosen so that a user who never opens Settings still gets the
// intended product: local-only, Ctrl+Space, automatic model choice.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Appearance selects the interface theme.
type Appearance string

const (
	AppearanceDark   Appearance = "dark"
	AppearanceLight  Appearance = "light"
	AppearanceSystem Appearance = "system"
)

// ModelSelection is how the local model tier is chosen.
type ModelSelection string

const (
	ModelAuto   ModelSelection = "auto"
	ModelManual ModelSelection = "manual"
)

// Config is the whole settings document.
type Config struct {
	Version int `json:"version"`

	Hotkey     string     `json:"hotkey"`
	Appearance Appearance `json:"appearance"`
	// ReduceMotion honours users who find the entrance animation distracting,
	// and mirrors the OS accessibility setting when enabled.
	ReduceMotion bool `json:"reduce_motion"`
	// HighContrast strengthens the glass surfaces and borders.
	HighContrast bool `json:"high_contrast"`
	// LaunchOnStartup registers the run key at login.
	LaunchOnStartup bool `json:"launch_on_startup"`
	// HideOnBlur dismisses the panel when focus moves elsewhere, the behaviour
	// people expect from a launcher. Some users would rather keep a result on
	// screen while they work, so it is theirs to choose.
	HideOnBlur bool `json:"hide_on_blur"`

	Model Model `json:"model"`

	Privacy Privacy `json:"privacy"`
}

// Model holds inference-runtime preferences.
type Model struct {
	Selection ModelSelection `json:"selection"`
	// ManualID pins a specific catalogue entry when Selection is manual.
	ManualID string `json:"manual_id,omitempty"`
	// KeepLoaded holds the model in memory between requests for instant
	// responses, at the cost of resident RAM.
	KeepLoaded bool `json:"keep_loaded"`
	// AutoUnloadMinutes releases the model after this much idle time. Zero
	// disables auto-unload.
	//
	// Deliberately short. The weights are loaded when the panel opens and let go
	// soon after, so an assistant nobody is talking to holds nothing. Reloading
	// costs a few seconds and happens while the user is typing.
	AutoUnloadMinutes int `json:"auto_unload_minutes"`
	// LowMemoryMode forces the conservative tier regardless of detected
	// hardware.
	LowMemoryMode bool `json:"low_memory_mode"`
	// GPUOffload permits moving layers onto the GPU when VRAM allows.
	GPUOffload bool `json:"gpu_offload"`
}

// Privacy governs what leaves the machine and what is retained locally.
type Privacy struct {
	// LocalOnly is the default and the product promise: nothing leaves the PC.
	LocalOnly bool `json:"local_only"`
	// StoreHistory keeps the local action history.
	StoreHistory bool `json:"store_history"`
	// HistoryRetentionDays prunes older entries. Zero keeps them indefinitely.
	HistoryRetentionDays int `json:"history_retention_days"`
	// RememberPreferences enables the local memory of preferred installs.
	RememberPreferences bool `json:"remember_preferences"`
	// AllowWeb lets Vela look things up online. It is the one setting that
	// breaks the local-only promise, so answers that used it say so.
	AllowWeb bool `json:"allow_web"`
}

// CurrentVersion is bumped when a migration is required.
const CurrentVersion = 4

// Default returns the shipped configuration.
func Default() Config {
	return Config{
		Version:      CurrentVersion,
		Hotkey:       "Ctrl+Space",
		Appearance:   AppearanceSystem,
		ReduceMotion: false,
		HighContrast: false,
		HideOnBlur:   true,
		Model: Model{
			Selection:         ModelAuto,
			KeepLoaded:        true,
			AutoUnloadMinutes: 3,
			GPUOffload:        true,
		},
		Privacy: Privacy{
			LocalOnly:            true,
			StoreHistory:         true,
			HistoryRetentionDays: 30,
			RememberPreferences:  true,
			AllowWeb:             true,
		},
	}
}

// Validate repairs out-of-range or unknown values in place, returning the list
// of repairs made. A corrupt settings file must never stop the app booting.
func (c *Config) Validate() []string {
	def := Default()
	var fixed []string

	if c.Version <= 0 || c.Version > CurrentVersion {
		c.Version = CurrentVersion
		fixed = append(fixed, "version")
	}
	if c.Hotkey == "" {
		c.Hotkey = def.Hotkey
		fixed = append(fixed, "hotkey")
	}
	switch c.Appearance {
	case AppearanceDark, AppearanceLight, AppearanceSystem:
	default:
		c.Appearance = def.Appearance
		fixed = append(fixed, "appearance")
	}
	switch c.Model.Selection {
	case ModelAuto:
	case ModelManual:
		if c.Model.ManualID == "" {
			c.Model.Selection = ModelAuto
			fixed = append(fixed, "model.selection")
		}
	default:
		c.Model.Selection = def.Model.Selection
		fixed = append(fixed, "model.selection")
	}
	if c.Model.AutoUnloadMinutes < 0 || c.Model.AutoUnloadMinutes > 24*60 {
		c.Model.AutoUnloadMinutes = def.Model.AutoUnloadMinutes
		fixed = append(fixed, "model.auto_unload_minutes")
	}
	if c.Privacy.HistoryRetentionDays < 0 || c.Privacy.HistoryRetentionDays > 3650 {
		c.Privacy.HistoryRetentionDays = def.Privacy.HistoryRetentionDays
		fixed = append(fixed, "privacy.history_retention_days")
	}
	return fixed
}

// Store owns the settings file and serialises access to it.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
	// Repairs records what Validate had to fix on load, so the UI can mention
	// it in Diagnostics rather than silently changing the user's settings.
	Repairs []string
}

// Load reads the settings file, falling back to defaults when it is missing or
// unreadable. A parse failure preserves the broken file as .corrupt for
// diagnostics instead of overwriting it blind.
func Load(path string) (*Store, error) {
	s := &Store{path: path, cfg: Default()}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return s, s.Save()
		}
		return s, fmt.Errorf("read settings: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(stripBOM(data), &cfg); err != nil {
		_ = os.WriteFile(path+".corrupt", data, 0o600)
		s.Repairs = append(s.Repairs, "settings file was unreadable and has been reset")
		return s, s.Save()
	}
	migrated := migrate(&cfg)
	s.Repairs = cfg.Validate()
	s.cfg = cfg
	if migrated || len(s.Repairs) > 0 {
		return s, s.Save()
	}
	return s, nil
}

// Get returns a copy of the current configuration.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// Update applies fn to a copy of the config, validates it, and persists it.
func (s *Store) Update(fn func(*Config)) (Config, error) {
	s.mu.Lock()
	next := s.cfg
	fn(&next)
	next.Validate()
	s.cfg = next
	s.mu.Unlock()
	return next, s.Save()
}

// Save writes the settings atomically: a crash mid-write must not leave a
// truncated file that fails to parse next launch.
func (s *Store) Save() error {
	s.mu.RLock()
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	path := s.path
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// migrate brings an older settings document up to the current shape.
//
// A boolean added after the fact unmarshals to false when the key is absent,
// which silently flips behaviour for everyone who already has a settings file.
// Every new flag therefore needs an explicit migration that restores what the
// previous version actually did.
func migrate(c *Config) bool {
	if c.Version >= CurrentVersion {
		return false
	}
	if c.Version < 2 {
		// hide_on_blur arrived in v2. Before it, the panel always dismissed
		// itself when focus moved away.
		c.HideOnBlur = true
	}
	if c.Version < 3 {
		// allow_web arrived in v3, switched on because the user asked for it.
		// An absent key would otherwise read as a deliberate refusal.
		c.Privacy.AllowWeb = true
	}
	if c.Version < 4 {
		// Vela used to load the model at startup and hold it for twenty idle
		// minutes. It now loads when the panel opens and lets go after three,
		// and a settings file written before that change would quietly keep the
		// old behaviour: the one thing the change exists to stop.
		c.Model.AutoUnloadMinutes = Default().Model.AutoUnloadMinutes
	}
	c.Version = CurrentVersion
	return true
}

// utf8BOM is what Windows text tools put at the front of a file.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// stripBOM removes a leading UTF-8 byte-order mark.
//
// Go's JSON decoder rejects a BOM outright, and on Windows a settings file that
// has been through Notepad, PowerShell's Set-Content, or any number of editors
// will have one. Treating that as corruption and resetting the user's settings
// would be losing their configuration over a formality.
func stripBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, utf8BOM)
}
