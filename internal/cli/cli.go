package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/dl-alexandre/UPS-CLI/internal/api"
	"github.com/dl-alexandre/UPS-CLI/internal/config"
	fleetcmd "github.com/dl-alexandre/UPS-CLI/internal/fleetcmd"
	"github.com/dl-alexandre/UPS-CLI/internal/output"
	"github.com/dl-alexandre/cli-tools/cache"
	"github.com/mattn/go-isatty"
)

// CLI is the main command-line interface structure using Kong
type CLI struct {
	Globals

	List        ListCmd        `cmd:"" hidden:"" help:"List all resources"`
	Get         GetCmd         `cmd:"" hidden:"" help:"Get a resource by ID"`
	Search      SearchCmd      `cmd:"" hidden:"" help:"Search for resources"`
	Version     VersionCmd     `cmd:"" help:"Show version information"`
	CheckUpdate UpdateCheckCmd `cmd:"" help:"Check for available updates"`
	Completion  CompletionCmd  `cmd:"" help:"Generate shell completion script"`
	Track       TrackCmd       `cmd:"" help:"Track one or more UPS shipments"`
	Exceptions  ExceptionsCmd  `cmd:"" help:"Report delivery exceptions for UPS shipments"`
	Rate        RateCmd        `cmd:"" help:"Get shipping rates"`
	Ship        ShipCmd        `cmd:"" help:"Create or validate shipments"`
}

// Globals contains global flags available to all commands
type Globals struct {
	ConfigFile string `help:"Config file path" short:"c" env:"ups_CONFIG"`
	APIURL     string `name:"api-url" aliases:"apiurl" help:"API base URL" env:"ups_API_URL"`
	Timeout    int    `help:"Request timeout in seconds" default:"30" env:"ups_TIMEOUT"`
	NoCache    bool   `help:"Disable caching" env:"ups_NO_CACHE"`
	CacheDir   string `help:"Cache directory" env:"ups_CACHE_DIR"`
	CacheTTL   int    `help:"Cache TTL in minutes" default:"60" env:"ups_CACHE_TTL"`
	Verbose    bool   `help:"Enable verbose output" short:"v" env:"ups_VERBOSE"`
	Debug      bool   `help:"Enable debug output" env:"ups_DEBUG"`
	Format     string `help:"Output format: table, json, markdown" default:"table" enum:"table,json,markdown" env:"ups_FORMAT"`

	// Runtime dependencies (initialized by AfterApply)
	Config *config.Config `kong:"-"`
	Cache  cache.Cache    `kong:"-"`
	Client *api.Client    `kong:"-"`
}

// AfterApply initializes runtime dependencies after flag parsing
func (g *Globals) AfterApply() error {
	// Skip initialization for help and version commands
	if g.ConfigFile == "" && g.APIURL == "" {
		return nil
	}

	// Load configuration
	flags := config.Flags{
		ConfigFile: g.ConfigFile,
		APIURL:     g.APIURL,
		Timeout:    g.Timeout,
		NoCache:    g.NoCache,
		CacheDir:   g.CacheDir,
		CacheTTL:   g.CacheTTL,
		Verbose:    g.Verbose,
		Debug:      g.Debug,
		Format:     g.Format,
	}

	cfg, err := config.Load(flags)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	g.Config = cfg

	// Initialize cache if enabled
	if !g.NoCache && cfg.Cache.Enabled {
		g.Cache = cache.New(cfg.Cache.Dir, cfg.Cache.TTL)
	}

	// Initialize API client
	g.Client = api.NewClient(api.ClientOptions{
		BaseURL: cfg.API.URL,
		Timeout: cfg.API.Timeout,
		Verbose: g.Verbose,
		Debug:   g.Debug,
	})

	return nil
}

// ShouldUseColor determines if color output should be used
func (g *Globals) ShouldUseColor() bool {
	return isatty.IsTerminal(os.Stdout.Fd())
}

// GetPrinter returns an output printer based on format
func (g *Globals) GetPrinter() *output.Printer {
	return output.NewPrinter(g.Format, g.ShouldUseColor())
}

// ListCmd handles the list command
type ListCmd struct {
	Limit  int    `help:"Maximum number of results" default:"20"`
	Offset int    `help:"Offset for pagination" default:"0"`
	Format string `help:"Output format (overrides global)" kong:"-"`
}

func (c *ListCmd) Run(globals *Globals) error {
	if globals == nil || globals.Client == nil {
		return fmt.Errorf("list uses the generic example API; configure --api-url or a config file before using it")
	}
	if c.Limit < 1 || c.Offset < 0 {
		return fmt.Errorf("limit must be positive and offset must not be negative")
	}
	format := c.Format
	if format == "" {
		format = globals.Format
	}

	ctx := context.Background()
	items, err := globals.Client.List(ctx, c.Limit, c.Offset)
	if err != nil {
		return err
	}

	printer := output.NewPrinter(format, globals.ShouldUseColor())
	return printer.PrintItems(items)
}

// GetCmd handles the get command
type GetCmd struct {
	ID     string `arg:"" help:"Resource ID to retrieve"`
	Format string `help:"Output format (overrides global)" kong:"-"`
}

func (c *GetCmd) Run(globals *Globals) error {
	if globals == nil || globals.Client == nil {
		return fmt.Errorf("get uses the generic example API; configure --api-url or a config file before using it")
	}
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("resource ID cannot be empty")
	}
	format := c.Format
	if format == "" {
		format = globals.Format
	}

	ctx := context.Background()
	item, err := globals.Client.Get(ctx, c.ID)
	if err != nil {
		return err
	}

	printer := output.NewPrinter(format, globals.ShouldUseColor())
	return printer.PrintItem(item)
}

// SearchCmd handles the search command
type SearchCmd struct {
	Query  string `arg:"" help:"Search query"`
	Limit  int    `help:"Maximum number of results" default:"10"`
	Format string `help:"Output format (overrides global)" kong:"-"`
}

func (c *SearchCmd) Run(globals *Globals) error {
	if globals == nil || globals.Client == nil {
		return fmt.Errorf("search uses the generic example API; configure --api-url or a config file before using it")
	}
	if strings.TrimSpace(c.Query) == "" {
		return fmt.Errorf("search query cannot be empty")
	}
	if c.Limit < 1 {
		return fmt.Errorf("limit must be positive")
	}
	format := c.Format
	if format == "" {
		format = globals.Format
	}

	ctx := context.Background()
	items, err := globals.Client.Search(ctx, c.Query, c.Limit)
	if err != nil {
		return err
	}

	printer := output.NewPrinter(format, globals.ShouldUseColor())
	return printer.PrintItems(items)
}

// VersionCmd handles the version command
type VersionCmd struct{}

func (c *VersionCmd) Run() error {
	// Version is handled in main.go
	return nil
}

// CompletionCmd handles shell completion generation
type CompletionCmd struct {
	Shell string `arg:"" help:"Shell: bash, zsh, fish, powershell" enum:"bash,zsh,fish,powershell"`
}

func (c *CompletionCmd) Run(ctx *kong.Context) error {
	return fleetcmd.Complete(ctx, c.Shell)
}
