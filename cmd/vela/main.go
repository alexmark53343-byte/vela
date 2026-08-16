//go:build windows

// Command vela is the resident assistant: a tray presence, a global hotkey and
// a floating panel.
//
// Build with -ldflags "-H windowsgui" so no console window appears.
package main

import (
	"fmt"
	"os"
	"runtime"

	"path/filepath"

	"github.com/alexm/vela/internal/appstate"
	"github.com/alexm/vela/internal/config"
	"github.com/alexm/vela/internal/logx"
	"github.com/alexm/vela/internal/paths"
	"github.com/alexm/vela/internal/shell"
	"github.com/alexm/vela/internal/win"
)

func init() {
	// Every window, the tray icon and the hotkey belong to this thread, and
	// Win32 requires them all to be serviced by the thread that created them.
	runtime.LockOSThread()
}

func main() {
	if err := run(); err != nil {
		fatal(err)
	}
}

func run() error {
	// A one-shot flag so the shortcut can be created without hunting through
	// Settings, and so the shell-link code can be exercised on its own.
	if len(os.Args) > 1 && os.Args[1] == "--shortcuts" {
		return createShortcuts()
	}

	// A second instance would fight the first for the global hotkey and the
	// tray slot. Hand the user back to the one already running instead.
	only, err := win.SingleInstance("Local\\VelaSingleInstance")
	if err != nil {
		return fmt.Errorf("single-instance check: %w", err)
	}
	if !only {
		return nil
	}

	logDir, err := paths.Logs()
	if err != nil {
		return fmt.Errorf("resolve log directory: %w", err)
	}
	// Diagnostics can raise the level without a rebuild: VELA_LOG_LEVEL=debug.
	level := logx.Info
	if os.Getenv("VELA_LOG_LEVEL") == "debug" {
		level = logx.Debug
	}
	log, err := logx.New(logDir, level)
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer log.Close()

	cfgPath, err := paths.ConfigFile()
	if err != nil {
		return fmt.Errorf("resolve settings path: %w", err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		// A broken settings file is recoverable: Load already fell back to
		// defaults, so record it and carry on rather than refusing to start.
		log.Warn("config.load_degraded", logx.F("error", err.Error()))
	}
	if len(cfg.Repairs) > 0 {
		log.Warn("config.repaired", logx.F("fields", cfg.Repairs))
	}

	state := appstate.New()
	state.Observe(func(c appstate.Change) {
		log.Debug("state.changed", logx.F("from", string(c.From), "to", string(c.To)))
	})

	app := shell.New(log, cfg, state)
	if err := app.Run(); err != nil {
		log.Error("shell.failed", err, nil)
		return err
	}
	log.Info("shell.stopped", nil)
	return nil
}

// fatal reports a startup failure. With -H windowsgui there is no console, so
// the message goes to a message box as well as stderr.
func fatal(err error) {
	fmt.Fprintln(os.Stderr, "vela:", err)
	win.MessageBox("Vela couldn't start", err.Error())
	os.Exit(1)
}

// createShortcuts puts Vela on the Desktop and in the Start Menu, then reports
// what it managed. Run as: Vela.exe --shortcuts
func createShortcuts() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate the application: %w", err)
	}
	cacheDir, _ := paths.Cache()
	icon := filepath.Join(cacheDir, "vela.ico")
	// The icon is generated on first run, so it may not exist yet on a cold
	// machine; a shortcut without one is still a working shortcut.
	if _, statErr := os.Stat(icon); statErr != nil {
		icon = ""
	}

	var made, failed []string
	place := func(dir, label string, err error) {
		if err != nil {
			failed = append(failed, label+": "+err.Error())
			return
		}
		link := filepath.Join(dir, "Vela.lnk")
		if err := win.CreateShortcut(link, exe, "Vela — local AI assistant", icon); err != nil {
			failed = append(failed, label+": "+err.Error())
			return
		}
		made = append(made, link)
	}

	desktop, dErr := win.DesktopPath()
	place(desktop, "Desktop", dErr)
	startMenu, sErr := win.StartMenuPath()
	place(startMenu, "Start Menu", sErr)

	for _, m := range made {
		fmt.Println("created:", m)
	}
	for _, f := range failed {
		fmt.Fprintln(os.Stderr, "failed:", f)
	}
	if len(made) == 0 {
		return fmt.Errorf("no shortcut could be created")
	}
	return nil
}
