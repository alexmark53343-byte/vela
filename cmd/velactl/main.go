// Command velactl is Vela in a terminal, on any system.
//
// On macOS it is the only way to use Vela. On Windows it exists because the
// graphical build is linked with -H windowsgui and therefore has nowhere to
// print: a console version means the same pipeline can be driven, scripted and
// watched from a command line on the machine it was written on.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/alexm/vela/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	os.Exit(cli.Run(ctx, os.Args[1:], cli.Options{}))
}
