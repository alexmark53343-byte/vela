package executor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Reveal opens a path in Windows Explorer, selecting the item when it is a file.
//
// The path is checked against the filesystem and the forbidden list here as
// well as by the caller. This function is one `explorer.exe` away from being a
// way to launch anything, so it verifies rather than trusts.
func Reveal(path string) error {
	if path == "" {
		return fmt.Errorf("no path given")
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return fmt.Errorf("only full paths can be opened")
	}
	if Forbidden(clean) {
		return fmt.Errorf("that location is off limits")
	}

	info, err := os.Stat(clean)
	if err != nil {
		return fmt.Errorf("that no longer exists")
	}

	// Arguments are passed as a slice, never through a shell, so a path
	// containing quotes or ampersands cannot become extra commands.
	var cmd *exec.Cmd
	if info.IsDir() {
		cmd = exec.Command("explorer.exe", clean)
	} else {
		cmd = exec.Command("explorer.exe", "/select,"+clean)
	}
	// explorer.exe returns a non-zero exit code even on success, so its status
	// is not evidence of anything; the Stat above is the real check.
	_ = cmd.Start()
	return nil
}
