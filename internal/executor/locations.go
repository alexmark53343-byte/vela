// Package executor runs allowlisted tools against the real machine.
//
// This is the only place in Vela that touches the filesystem or the process
// table on a request's behalf. The model never names a path: it names a place
// from a fixed list, and the resolution from that name to a directory happens
// here, where it can be checked.
package executor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexm/vela/internal/intent"
)

// Root is a resolved place to search.
type Root struct {
	Location intent.Location
	Path     string
	// Deep marks roots large enough that a full recursive walk is a bad idea
	// without a depth limit.
	Deep bool
	// Everywhere marks a root the user explicitly asked to search in full.
	Everywhere bool
}

// forbiddenPrefixes are directories Vela will not *modify*, whatever asks.
//
// Reading is a different question from writing, and they are treated
// differently on purpose. The user owns this machine and may reasonably want to
// search every corner of it; writing into the Windows installation is how a
// helpful assistant breaks the operating system, and no request phrasing makes
// that a good idea. The check is on the resolved path, so it cannot be dodged
// by a clever location name.
var forbiddenPrefixes = []string{
	`c:\windows`,
	`c:\$recycle.bin`,
	`c:\system volume information`,
	`c:\programdata\microsoft\windows\wer`,
	`c:\pagefile.sys`,
	`c:\hiberfil.sys`,
}

// Forbidden reports whether a path may be written to.
func Forbidden(path string) bool {
	p := strings.ToLower(filepath.Clean(path))
	for _, bad := range forbiddenPrefixes {
		if p == bad || strings.HasPrefix(p, bad+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// Resolve turns the model's named locations into real directories.
//
// Unknown names simply produce no root: there is no path arithmetic here that
// a crafted name could steer.
func Resolve(locations []intent.Location) ([]Root, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("could not find your user folder: %w", err)
	}

	var roots []Root
	seen := map[string]bool{}
	add := func(loc intent.Location, path string, deep bool) {
		if path == "" || Forbidden(path) {
			return
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			return
		}
		key := strings.ToLower(filepath.Clean(path))
		if seen[key] {
			return
		}
		seen[key] = true
		roots = append(roots, Root{Location: loc, Path: path, Deep: deep})
	}

	addEverywhere := func(loc intent.Location, path string) {
		before := len(roots)
		add(loc, path, true)
		if len(roots) > before {
			roots[len(roots)-1].Everywhere = true
		}
	}

	for _, loc := range locations {
		switch loc {
		case intent.LocUserProfile:
			add(loc, home, true)
		case intent.LocAppData:
			add(loc, os.Getenv("APPDATA"), true)
			add(loc, os.Getenv("LOCALAPPDATA"), true)
		case intent.LocDocuments:
			add(loc, filepath.Join(home, "Documents"), false)
		case intent.LocDownloads:
			add(loc, filepath.Join(home, "Downloads"), false)
		case intent.LocDesktop:
			add(loc, filepath.Join(home, "Desktop"), false)
		case intent.LocPictures:
			add(loc, filepath.Join(home, "Pictures"), false)
		case intent.LocVideos:
			add(loc, filepath.Join(home, "Videos"), false)
		case intent.LocProgramFiles:
			add(loc, os.Getenv("ProgramFiles"), true)
			add(loc, os.Getenv("ProgramFiles(x86)"), true)
		case intent.LocAllDrives:
			for _, d := range drives() {
				addEverywhere(loc, d)
			}
		}
	}
	return roots, nil
}

// drives lists the fixed drive roots.
func drives() []string {
	var out []string
	for c := 'C'; c <= 'Z'; c++ {
		path := string(c) + `:\`
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			out = append(out, path)
		}
	}
	return out
}

// Label names a location for a user.
func Label(loc intent.Location) string {
	switch loc {
	case intent.LocUserProfile:
		return "your user folder"
	case intent.LocAppData:
		return "application data"
	case intent.LocDocuments:
		return "Documents"
	case intent.LocDownloads:
		return "Downloads"
	case intent.LocDesktop:
		return "the Desktop"
	case intent.LocPictures:
		return "Pictures"
	case intent.LocVideos:
		return "Videos"
	case intent.LocProgramFiles:
		return "installed programs"
	case intent.LocAllDrives:
		return "every drive"
	}
	return string(loc)
}

// unsearchable lists the few places a file search skips even when the user asks
// for the whole computer.
//
// This is a speed decision, not a permission one: these trees hold no documents
// a person is looking for, and walking them turns a ten-second search into a
// ten-minute one. Everything else on every drive is fair game.
var unsearchable = []string{
	`\windows\winsxs`,
	`\windows\servicing`,
	`\windows\system32\driverstore`,
	`\$recycle.bin`,
	`\system volume information`,
}

// Unsearchable reports whether walking a path is a waste of the user's time.
func Unsearchable(path string) bool {
	p := strings.ToLower(filepath.Clean(path))
	for _, skip := range unsearchable {
		if strings.Contains(p, skip) {
			return true
		}
	}
	return false
}
