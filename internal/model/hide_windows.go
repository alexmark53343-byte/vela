//go:build windows

package model

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps the inference runtime out of sight.
//
// Without this, every model load flashes a console window onto the user's
// desktop, which is the opposite of an assistant that lives quietly in the
// background.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}
