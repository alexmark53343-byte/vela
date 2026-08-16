//go:build !windows

package model

import "os/exec"

// hideWindow is a no-op away from Windows; it exists so the package still
// builds for tooling and tests on other platforms.
func hideWindow(cmd *exec.Cmd) {}
