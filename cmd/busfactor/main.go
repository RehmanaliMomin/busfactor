// Command busfactor reports who would break your project if they won the lottery.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/RehmanaliMomin/busfactor/internal/cli"
)

// version is set by GoReleaser via -ldflags.
var version = "dev"

func main() {
	if version == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			version = bi.Main.Version
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, version)
	stop()
	os.Exit(code)
}
