package main

import (
	"fmt"
	"os"
	"time"

	"github.com/alecthomas/kong"
	"github.com/dl-alexandre/UPS-CLI/internal/cli"
	fleetcmd "github.com/dl-alexandre/UPS-CLI/internal/fleetcmd"
	"github.com/dl-alexandre/cli-tools/cache"
	cliver "github.com/dl-alexandre/cli-tools/version"
)

var (
	version   = "dev"
	gitCommit = "unknown"
	buildTime = "unknown"
)

func main() {
	(fleetcmd.Config{
		Name: "ups", Version: version, Repository: "dl-alexandre/UPS-CLI",
		Model:       func() any { return &cli.CLI{} },
		Credentials: [][]string{{"UPS_CLIENT_ID", "UPS_CLIENT_SECRET"}},
	}).Start()

	// Set version info in cli-tools
	cliver.Version = version
	cliver.GitCommit = gitCommit
	cliver.BuildTime = buildTime
	cliver.BinaryName = "ups"

	var c cli.CLI
	ctx := fleetcmd.Parse(&c,
		kong.Name("ups"),
		kong.Description("CLI for UPS APIs (Tracking, Rating, Shipping)"),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact: true,
		}),
		kong.Vars{
			"version": version,
		},
	)

	if ctx.Command() == "version" {
		fmt.Printf("ups %s (commit: %s) built %s\n", cliver.Version, cliver.GitCommit, cliver.BuildTime)
		os.Exit(0)
	}

	// Run auto-update check in background (after initialization)
	// This runs asynchronously and won't block the main command
	go func() {
		// Small delay to not interfere with command output
		time.Sleep(100 * time.Millisecond)

		// Use a minimal cache for update checks
		updateCache := cache.New(cache.DefaultDir("ups"), 24*time.Hour)
		cli.AutoUpdateCheck(updateCache)
	}()

	if err := ctx.Run(&c.Globals); err != nil {
		fleetcmd.Report(err, fleetcmd.MachineOutput(os.Args[1:], true))
		os.Exit(1)
	}
}
