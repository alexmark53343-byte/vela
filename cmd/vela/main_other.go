//go:build !windows

// Command vela on macOS and Linux is the same assistant without the window.
//
// The tray icon, the global hotkey and the frosted panel are Win32 all the way
// down and cannot follow onto a Mac without a C toolchain, which this project
// deliberately does not have. What can follow is everything that matters:
// understanding a request, planning it, refusing what should be refused, and
// verifying what it did.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/alexm/vela/internal/cli"
)

func main() {
	// Ctrl-C during a model load should stop the load, not orphan it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	os.Exit(cli.Run(ctx, os.Args[1:], cli.Options{}))
}
