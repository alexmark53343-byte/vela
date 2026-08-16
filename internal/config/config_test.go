package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsMatchTheProductPromise(t *testing.T) {
	c := Default()
	if c.Hotkey != "Ctrl+Space" {
		t.Errorf("default hotkey = %q, want Ctrl+Space", c.Hotkey)
	}
	if !c.Privacy.LocalOnly {
		t.Error("local-only must be the default; nothing leaves the PC unless asked")
	}
	if c.Model.Selection != ModelAuto {
		t.Error("model selection must default to automatic")
	}
}

func TestValidateRepairsGarbageInsteadOfRefusingToBoot(t *testing.T) {
	c := Config{
		Version:    99,
		Hotkey:     "",
		Appearance: "chartreuse",
		Model:      Model{Selection: "telepathy", AutoUnloadMinutes: -5},
		Privacy:    Privacy{HistoryRetentionDays: -1},
	}
	fixed := c.Validate()

	if c.Hotkey != Default().Hotkey || c.Appearance != Default().Appearance {
		t.Errorf("bad values were not repaired: %+v", c)
	}
	if c.Model.Selection != ModelAuto || c.Model.AutoUnloadMinutes < 0 {
		t.Errorf("model settings were not repaired: %+v", c.Model)
	}
	if c.Privacy.HistoryRetentionDays < 0 {
		t.Error("negative retention was not repaired")
	}
	if len(fixed) < 5 {
		t.Errorf("repairs reported %v, expected every broken field to be listed", fixed)
	}
}

func TestManualSelectionWithoutAModelFallsBackToAuto(t *testing.T) {
	c := Default()
	c.Model.Selection = ModelManual
	c.Model.ManualID = ""
	c.Validate()
	if c.Model.Selection != ModelAuto {
		t.Error("manual selection with no model pinned must fall back to automatic")
	}
}

func TestLoadCreatesTheFileOnFirstRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	store, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("settings file was not written: %v", err)
	}
	if store.Get().Hotkey != "Ctrl+Space" {
		t.Error("first run did not get the default hotkey")
	}
}

func TestCorruptSettingsArePreservedAndReset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{not json at all"), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path)
	if err != nil {
		t.Fatalf("a corrupt settings file must not stop startup: %v", err)
	}
	if store.Get().Hotkey != "Ctrl+Space" {
		t.Error("defaults were not applied after a corrupt read")
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Error("the unreadable file should be kept for diagnostics, not discarded")
	}
	if len(store.Repairs) == 0 {
		t.Error("the reset should be reported, not silent")
	}
}

func TestUpdatePersistsAndValidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	store, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.Update(func(c *Config) {
		c.Hotkey = "Ctrl+Shift+K"
		c.Model.AutoUnloadMinutes = 999999 // out of range; must be repaired
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Get().Hotkey != "Ctrl+Shift+K" {
		t.Error("the hotkey change did not survive a reload")
	}
	if reloaded.Get().Model.AutoUnloadMinutes != Default().Model.AutoUnloadMinutes {
		t.Error("the out-of-range value was persisted instead of repaired")
	}
}

func TestSaveLeavesNoTemporaryFileBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	store, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Error("the atomic write left its temporary file in place")
	}
}

// TestMigrationRestoresBehaviourForExistingUsers is a regression test.
//
// hide_on_blur was added after v1 shipped. An absent JSON key unmarshals to
// false, which would have silently stopped every existing installation from
// dismissing the panel on focus loss.
func TestMigrationRestoresBehaviourForExistingUsers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	v1 := `{"version":1,"hotkey":"Ctrl+Space","appearance":"dark"}`
	if err := os.WriteFile(path, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Get()
	if !cfg.HideOnBlur {
		t.Error("a v1 settings file must keep dismiss-on-blur, not silently lose it")
	}
	if cfg.Version != CurrentVersion {
		t.Errorf("version = %d after migration, want %d", cfg.Version, CurrentVersion)
	}
	if cfg.Hotkey != "Ctrl+Space" {
		t.Error("migration overwrote a setting the user had chosen")
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Get().HideOnBlur {
		t.Error("the migration was not persisted")
	}
}

func TestMigrationLeavesCurrentDocumentsAlone(t *testing.T) {
	c := Default()
	c.HideOnBlur = false // the user turned it off on purpose
	if migrate(&c) {
		t.Fatal("a current-version document should not be migrated")
	}
	if c.HideOnBlur {
		t.Error("migration overrode a deliberate user choice")
	}
}

// TestByteOrderMarkDoesNotDestroySettings is a regression test.
//
// PowerShell's Set-Content and Notepad both write a UTF-8 BOM. Go's JSON
// decoder rejects it, which sent a perfectly good settings file down the
// corrupt-file path and silently reset every preference the user had chosen.
func TestByteOrderMarkDoesNotDestroySettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	doc := append([]byte{0xEF, 0xBB, 0xBF},
		[]byte(`{"version":2,"hotkey":"Ctrl+Alt+K","appearance":"light"}`)...)
	if err := os.WriteFile(path, doc, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Get()
	if cfg.Appearance != AppearanceLight {
		t.Errorf("appearance = %q; a BOM must not reset the user's settings", cfg.Appearance)
	}
	if cfg.Hotkey != "Ctrl+Alt+K" {
		t.Errorf("hotkey = %q; a BOM must not reset the user's settings", cfg.Hotkey)
	}
	if _, err := os.Stat(path + ".corrupt"); err == nil {
		t.Error("a BOM-prefixed file was quarantined as corrupt")
	}
}

func TestAppearanceFollowsTheSystemByDefault(t *testing.T) {
	// Matching the desktop without being asked is what a native utility does;
	// a hardcoded dark panel on a light desktop looks like a foreign object.
	if got := Default().Appearance; got != AppearanceSystem {
		t.Errorf("default appearance = %q, want %q", got, AppearanceSystem)
	}
}

func TestEveryAppearanceValueSurvivesValidation(t *testing.T) {
	for _, a := range []Appearance{AppearanceSystem, AppearanceLight, AppearanceDark} {
		c := Default()
		c.Appearance = a
		c.Validate()
		if c.Appearance != a {
			t.Errorf("appearance %q was rewritten to %q", a, c.Appearance)
		}
	}
}

// TestMigrationShortensIdleWindow covers the settings file the user already
// has. The change that stops Vela squatting on the graphics card lives in the
// defaults, and defaults do not reach anyone who has run the app before.
func TestMigrationShortensIdleWindow(t *testing.T) {
	c := Default()
	c.Version = 3
	c.Model.AutoUnloadMinutes = 20

	if !migrate(&c) {
		t.Fatal("a version 3 settings file was not migrated")
	}
	if c.Model.AutoUnloadMinutes != Default().Model.AutoUnloadMinutes {
		t.Errorf("idle window stayed at %d minutes after migration",
			c.Model.AutoUnloadMinutes)
	}
	if c.Version != CurrentVersion {
		t.Errorf("version %d after migration, want %d", c.Version, CurrentVersion)
	}
}
