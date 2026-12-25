// Command overwatch is a live, read-only board over the docs in your repos and their worktrees. Wiring only -
// everything else lives under internal/.
package main

import (
	"os"

	"github.com/adegoodyer/overwatch/internal/cli"
	"github.com/adegoodyer/overwatch/internal/version"
)

// Set at build time: -ldflags "-X main.release=v0.1.0 -X main.commit=1a2b3c4d".
var (
	release = "dev"
	commit  = "unknown"
)

func main() {
	if err := cli.New(version.Info{Release: release, Commit: commit}).Execute(); err != nil {
		os.Exit(1)
	}
}
