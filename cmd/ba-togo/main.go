// Command ba-togo converts decompiled C# models into Go and Python source code.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/arisu-archive/bluearchive-togo/internal/cli"
)

// Version is overridden at build time via -ldflags "-X main.Version=...".
var Version = "0.0.1"

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)
	return cli.Execute(ctx, Version, cli.IOStreams{
		In:  os.Stdin,
		Out: os.Stdout,
		Err: os.Stderr,
	}, os.Args[1:])
}
