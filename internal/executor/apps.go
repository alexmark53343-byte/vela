package executor

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// InstalledApp is something the user can start.
type InstalledApp struct {
	Name  string
	Path  string // the .lnk or .exe
	score int
}

// startMenuDirs are where Windows records what is installed, for this user and
// for the machine.
func startMenuDirs() []string {
	var out []string
	if p := os.Getenv("APPDATA"); p != "" {
		out = append(out, filepath.Join(p, `Microsoft\Windows\Start Menu\Programs`))
	}
	if p := os.Getenv("ProgramData"); p != "" {
		out = append(out, filepath.Join(p, `Microsoft\Windows\Start Menu\Programs`))
	}
	return out
}

// FindApp resolves a spoken name to something launchable.
//
// Looking on PATH was the naive version and it fails for almost every real
// application: CurseForge, Spotify and the rest are not on PATH, they are Start
// Menu shortcuts. That folder is Windows' own record of what is installed, and
// it is where a person looks too.
func FindApp(name string) (InstalledApp, bool) {
	want := normaliseApp(name)
	if want == "" {
		return InstalledApp{}, false
	}

	var found []InstalledApp
	for _, dir := range startMenuDirs() {
		filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".lnk" && ext != ".exe" {
				return nil
			}
			label := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
			flat := normaliseApp(label)

			score := 0
			switch {
			case flat == want:
				score = 100
			case strings.HasPrefix(flat, want):
				score = 70
			case strings.Contains(flat, want):
				score = 50
			case len(want) >= 4 && strings.Contains(want, flat) && len(flat) >= 4:
				// The user said more than the app is called: "curse forge"
				// matching an entry named "CurseForge" is the common case, but
				// so is "curse" matching it.
				score = 40
			default:
				return nil
			}
			// Uninstallers and readmes sit next to the real entry and would
			// otherwise win on name alone.
			if strings.Contains(flat, "uninstall") || strings.Contains(flat, "readme") ||
				strings.Contains(flat, "documentation") {
				return nil
			}
			found = append(found, InstalledApp{Name: label, Path: path, score: score})
			return nil
		})
	}

	if len(found) == 0 {
		return InstalledApp{}, false
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	return found[0], true
}

// normaliseApp reduces a name to letters and digits so "CurseForge",
// "curse forge" and "Curse-Forge" all compare equal.
func normaliseApp(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CloseApp asks a running program to quit, then checks that it did.
//
// The name the user says is matched against running process names the same way
// it is matched against Start Menu entries, so "curse forge" reaches
// CurseForge.exe. Killing is a last resort: a graceful close gives the program
// a chance to save, which matters when the thing being closed is a game.
func CloseApp(name string, p Phrases) Result {
	if _, err := SafeName(name); err != nil {
		return Result{Failed: err.Error()}
	}
	want := normaliseApp(name)
	if want == "" {
		return Result{Failed: fmt.Sprintf(p.NotRunning, name)}
	}

	// Follow the shortcut to the folder the application really lives in.
	// "CurseForge" is a shortcut to OverwolfLauncher.exe and its windows run as
	// Overwolf and OverwolfBrowser: the word the user said appears in no
	// process name at all, so matching on it alone finds nothing and reports
	// "not running" about an application that is plainly on screen.
	var installDir string
	if app, ok := FindApp(name); ok {
		if target, err := resolveTarget(app.Path); err == nil && target != "" {
			installDir = strings.ToLower(filepath.Dir(target))
		}
	}

	procs, err := process.Processes()
	if err != nil {
		return Result{Failed: "the process list could not be read"}
	}

	var targets []*process.Process
	var label string
	for _, proc := range procs {
		n, err := proc.Name()
		if err != nil {
			continue
		}
		flat := normaliseApp(strings.TrimSuffix(n, filepath.Ext(n)))

		match := flat == want || strings.Contains(flat, want) ||
			(len(flat) >= 4 && strings.Contains(want, flat))
		if !match && installDir != "" {
			// Anything running out of the application's own folder is part of
			// it, whatever the executable happens to be called.
			if exe, err := proc.Exe(); err == nil && exe != "" {
				match = strings.HasPrefix(strings.ToLower(exe), installDir)
			}
		}
		if match {
			targets = append(targets, proc)
			if label == "" {
				label = n
			}
		}
	}
	if len(targets) == 0 {
		return Result{Failed: fmt.Sprintf(p.NotRunning, name)}
	}

	for _, proc := range targets {
		// Ask first. Terminate is the graceful path on Windows; Kill would take
		// unsaved work with it.
		_ = proc.Terminate()
	}
	time.Sleep(700 * time.Millisecond)

	// Verification: read the process table again rather than trusting the call.
	still := 0
	for _, proc := range targets {
		if running, err := proc.IsRunning(); err == nil && running {
			still++
		}
	}

	out := Result{Title: p.Closed, Summary: label}
	if still == 0 {
		out.Verified = true
		return out
	}
	// Refusing to close is common and legitimate: a document with unsaved
	// changes will hold the process open on purpose.
	out.Verified = false
	out.Notes = []string{fmt.Sprintf(p.StillRunning, still)}
	return out
}
