package executor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/alexm/vela/internal/intent"
)

// SafeName strips anything that could turn a name into a path.
//
// The model produces this string, and a name like "..\..\Windows\evil.txt"
// would otherwise place a file wherever it liked. The location is chosen from a
// fixed list and the name is a name: keeping those two things separate is what
// makes creation bounded.
func SafeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("no name was given")
	}
	if strings.ContainsAny(name, `\/:*?"<>|`) || strings.Contains(name, "..") {
		return "", fmt.Errorf("%q is not a name Vela will use", name)
	}
	if len(name) > 120 {
		return "", fmt.Errorf("that name is too long")
	}
	// Windows refuses these regardless of extension.
	base := strings.ToUpper(strings.TrimSuffix(name, filepath.Ext(name)))
	for _, reserved := range []string{"CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3"} {
		if base == reserved {
			return "", fmt.Errorf("%q is a name Windows reserves", name)
		}
	}
	return name, nil
}

// Create makes a file or a folder and verifies it exists afterwards.
func Create(loc intent.Location, name string, folder bool, p Phrases) Result {
	safe, err := SafeName(name)
	if err != nil {
		return Result{Failed: err.Error()}
	}

	roots, err := Resolve([]intent.Location{loc})
	if err != nil || len(roots) == 0 {
		return Result{Failed: "Vela could not work out where to put it"}
	}
	dir := roots[0].Path
	target := filepath.Join(dir, safe)

	// The destination is re-checked here, not only at plan time: this is the
	// last point before the disk changes.
	if Forbidden(target) {
		return Result{Failed: "that location is off limits"}
	}
	if _, err := os.Stat(target); err == nil {
		return Result{Failed: fmt.Sprintf("%q already exists there", safe)}
	}

	if folder {
		err = os.MkdirAll(target, 0o755)
	} else {
		var f *os.File
		// O_EXCL so a file appearing between the check above and this line is a
		// failure rather than a silent overwrite.
		f, err = os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if f != nil {
			f.Close()
		}
	}
	if err != nil {
		return Result{Failed: "Windows refused: " + err.Error()}
	}

	// Verification: the tool says it created something, so check the disk
	// agrees before reporting it as done.
	info, statErr := os.Stat(target)
	if statErr != nil {
		return Result{Failed: "it was created but could not be confirmed"}
	}
	if info.IsDir() != folder {
		return Result{Failed: "what appeared is not what was asked for"}
	}

	kind := p.CreatedFile
	if folder {
		kind = p.CreatedFolder
	}
	return Result{
		Title:    kind,
		Summary:  safe,
		Verified: true,
		Matches: []Match{{
			Name: safe, Path: target, Dir: folder,
			Size: info.Size(), Modified: info.ModTime(),
		}},
	}
}

// Launch starts a program by name.
//
// Only names, never paths or arguments: the model cannot compose a command
// line here, which is the difference between opening an application and
// running one.
func Launch(name string, p Phrases) Result {
	if _, err := SafeName(name); err != nil {
		return Result{Failed: err.Error()}
	}

	app, ok := FindApp(name)
	if !ok {
		// Saying "not installed" is more useful than a launch that silently
		// does nothing, which is what happened before this lookup existed.
		return Result{Failed: fmt.Sprintf(p.NotInstalled, name)}
	}

	// Arguments go through as a slice, never a shell string, so a name with
	// quotes in it cannot become extra commands.
	cmd := exec.Command("explorer.exe", app.Path)
	if err := cmd.Start(); err != nil {
		return Result{Failed: fmt.Sprintf("Vela could not open %s", app.Name)}
	}
	return Result{
		Title:   p.Opened,
		Summary: app.Name,
		// Starting a program is not proof it stayed running, and Vela does not
		// claim what it cannot check.
		Verified: false,
		Notes:    []string{app.Path},
	}
}
