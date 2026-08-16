//go:build windows

package win

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// runKey is the per-user autostart list. HKCU rather than HKLM deliberately:
// starting an assistant for one user needs no administrator rights, and asking
// for them would be the wrong trade for a convenience setting.
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// appRunName identifies Vela's entry.
const appRunName = "Vela"

// SetLaunchOnStartup adds or removes Vela from the per-user autostart list.
func SetLaunchOnStartup(enabled bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("open the startup list: %w", err)
	}
	defer k.Close()

	if !enabled {
		err := k.DeleteValue(appRunName)
		if err != nil && !strings.Contains(err.Error(), "cannot find") {
			return fmt.Errorf("remove from startup: %w", err)
		}
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate the application: %w", err)
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	// Quoted, because a path with spaces would otherwise be read as a command
	// plus arguments.
	if err := k.SetStringValue(appRunName, `"`+exe+`"`); err != nil {
		return fmt.Errorf("add to startup: %w", err)
	}
	return nil
}

// LaunchesOnStartup reports whether the autostart entry is present and still
// points at this executable.
//
// A stale entry left by a copy that has been moved or deleted is worse than no
// entry: the setting would read as on while nothing starts.
func LaunchesOnStartup() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()

	value, _, err := k.GetStringValue(appRunName)
	if err != nil {
		return false
	}
	recorded := strings.Trim(strings.TrimSpace(value), `"`)
	exe, err := os.Executable()
	if err != nil {
		return recorded != ""
	}
	return strings.EqualFold(filepath.Clean(recorded), filepath.Clean(exe))
}
