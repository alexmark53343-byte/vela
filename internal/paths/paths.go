// Package paths resolves Vela's on-disk locations.
//
// Everything the application writes lives under one root so that "delete my
// data" is a single directory removal, per the local-first privacy stance.
package paths

import (
	"os"
	"path/filepath"
)

const appDir = "Vela"

// Root is the per-user data root, %LOCALAPPDATA%\Vela on Windows.
func Root() (string, error) {
	base, err := os.UserCacheDir() // LOCALAPPDATA on Windows
	if err != nil {
		base, err = os.UserConfigDir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(base, appDir), nil
}

func sub(name string) (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	p := filepath.Join(root, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		return "", err
	}
	return p, nil
}

// Logs holds structured run logs.
func Logs() (string, error) { return sub("logs") }

// Models holds downloaded local model weights.
func Models() (string, error) { return sub("models") }

// Runtime holds the managed inference runtime binaries.
func Runtime() (string, error) { return sub("runtime") }

// Cache holds regenerable artefacts such as the rendered app icon.
func Cache() (string, error) { return sub("cache") }

// Backups holds copies taken before Vela modifies third-party configuration.
func Backups() (string, error) { return sub("backups") }

// ConfigFile is the settings document.
func ConfigFile() (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(root, "settings.json"), nil
}
