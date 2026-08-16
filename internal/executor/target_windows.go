//go:build windows

package executor

import "github.com/alexm/vela/internal/win"

// resolveTarget follows a .lnk to the executable it points at.
func resolveTarget(linkPath string) (string, error) {
	return win.ResolveShortcut(linkPath)
}
