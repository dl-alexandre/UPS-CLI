package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dl-alexandre/UPS-CLI/internal/api"
	"github.com/dl-alexandre/UPS-CLI/internal/config"
)

const maxTrackingNumbers = 100

// TrackCmd handles single and bulk tracking requests.
type TrackCmd struct {
	TrackingNumbers []string `arg:"" optional:"" help:"One or more UPS tracking numbers"`
	File            string   `help:"Read tracking numbers from a newline-delimited file" short:"f"`
	Raw             bool     `help:"Output the raw UPS JSON response (single number only)" flag:"raw"`
	Format          string   `help:"Output format: table, json, markdown" default:"" kong:"-"`
}

func (c *TrackCmd) Run(globals *Globals) error {
	numbers, err := trackingInputs(c.TrackingNumbers, c.File)
	if err != nil {
		return err
	}
	if c.Raw && len(numbers) != 1 {
		return fmt.Errorf("--raw requires exactly one tracking number")
	}

	_, client, locale, err := newUPSRuntime(globals)
	if err != nil {
		return err
	}
	if globals.Verbose {
		fmt.Fprintf(os.Stderr, "Tracking %d shipment(s) in %s\n", len(numbers), globals.Config.UPS.Env)
		fmt.Fprintf(os.Stderr, "Base URL: %s\n", globals.Config.UPS.BaseURL)
	}

	ctx := context.Background()
	if c.Raw {
		body, err := client.TrackRaw(ctx, numbers[0], locale)
		if err != nil {
			return fmt.Errorf("tracking %s failed: %w", numbers[0], err)
		}
		if _, err := fmt.Fprintln(os.Stdout, string(body)); err != nil {
			return err
		}
		return nil
	}

	results := trackNumbers(ctx, client, numbers, locale)
	format := c.Format
	if format == "" {
		format = globals.Format
	}
	printer := globals.GetPrinter()
	if len(results) == 1 {
		if results[0].Error != "" {
			return fmt.Errorf("tracking %s failed: %s", results[0].TrackingNumber, results[0].Error)
		}
		if err := printer.PrintTracking(results[0].Tracking, format); err != nil {
			return err
		}
		return nil
	}
	if err := printer.PrintTrackingResults(results, format); err != nil {
		return err
	}
	return trackingFailures(results)
}

// ExceptionsCmd reports delivery exception activities across one or more
// tracking numbers. UPS tracking requests are made individually and combined
// into one report locally.
type ExceptionsCmd struct {
	TrackingNumbers []string `arg:"" optional:"" help:"One or more UPS tracking numbers"`
	File            string   `help:"Read tracking numbers from a newline-delimited file" short:"f"`
	Format          string   `help:"Output format: table, json, markdown" default:"" kong:"-"`
}

func (c *ExceptionsCmd) Run(globals *Globals) error {
	numbers, err := trackingInputs(c.TrackingNumbers, c.File)
	if err != nil {
		return err
	}
	_, client, locale, err := newUPSRuntime(globals)
	if err != nil {
		return err
	}
	results := trackNumbers(context.Background(), client, numbers, locale)
	exceptions := collectExceptions(results)
	format := c.Format
	if format == "" {
		format = globals.Format
	}
	if err := globals.GetPrinter().PrintExceptionReport(results, exceptions, format); err != nil {
		return err
	}
	return trackingFailures(results)
}

func trackingInputs(positional []string, filePath string) ([]string, error) {
	numbers := make([]string, 0, len(positional))
	for _, value := range positional {
		numbers = append(numbers, strings.TrimSpace(value))
	}
	if filePath != "" {
		file, err := os.Open(filePath)
		if err != nil {
			return nil, fmt.Errorf("failed to open tracking file: %w", err)
		}
		defer file.Close()
		fileNumbers, err := readTrackingNumbers(file)
		if err != nil {
			return nil, err
		}
		numbers = append(numbers, fileNumbers...)
	}
	if len(numbers) == 0 {
		return nil, fmt.Errorf("provide at least one tracking number or use --file")
	}
	if len(numbers) > maxTrackingNumbers {
		return nil, fmt.Errorf("too many tracking numbers: maximum is %d", maxTrackingNumbers)
	}

	seen := make(map[string]struct{}, len(numbers))
	for i, number := range numbers {
		if err := api.ValidateTrackingNumber(number); err != nil {
			return nil, fmt.Errorf("tracking number %d: %w", i+1, err)
		}
		key := strings.ToUpper(number)
		if _, exists := seen[key]; exists {
			return nil, fmt.Errorf("duplicate tracking number %q", number)
		}
		seen[key] = struct{}{}
	}
	return numbers, nil
}

func readTrackingNumbers(reader io.Reader) ([]string, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	numbers := make([]string, 0)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(numbers) >= maxTrackingNumbers {
			return nil, fmt.Errorf("too many tracking numbers: maximum is %d", maxTrackingNumbers)
		}
		numbers = append(numbers, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read tracking file: %w", err)
	}
	return numbers, nil
}

func newUPSRuntime(globals *Globals) (*config.Config, *api.Client, string, error) {
	if globals == nil {
		return nil, nil, "", fmt.Errorf("CLI configuration is unavailable")
	}
	if globals.Config == nil {
		flags := config.Flags{
			ConfigFile: globals.ConfigFile,
			APIURL:     globals.APIURL,
			Timeout:    globals.Timeout,
			NoCache:    globals.NoCache,
			CacheDir:   globals.CacheDir,
			CacheTTL:   globals.CacheTTL,
			Verbose:    globals.Verbose,
			Debug:      globals.Debug,
			Format:     globals.Format,
		}
		cfg, err := config.Load(flags)
		if err != nil {
			return nil, nil, "", fmt.Errorf("failed to load config: %w", err)
		}
		globals.Config = cfg
	}

	upsConfig := globals.Config.UPS
	if upsConfig.ClientID == "" || upsConfig.ClientSecret == "" {
		return nil, nil, "", fmt.Errorf("UPS credentials not configured; set UPS_CLIENT_ID and UPS_CLIENT_SECRET or add them to the config file")
	}
	timeout := globals.Config.API.Timeout
	if timeout <= 0 {
		timeout = 30
	}
	tokenProvider := api.NewTokenProvider(
		upsConfig.ClientID,
		upsConfig.ClientSecret,
		upsConfig.Env,
		upsConfig.BaseURL,
		globals.Config.GetCacheDir(),
	)
	client := api.NewClient(api.ClientOptions{
		BaseURL: upsConfig.BaseURL,
		Timeout: timeout,
		Verbose: globals.Verbose,
		Debug:   globals.Debug,
	})
	client.SetTokenProvider(tokenProvider)
	locale := upsConfig.Locale
	if locale == "" {
		locale = "en_US"
	}
	return globals.Config, client, locale, nil
}

func trackNumbers(ctx context.Context, client *api.Client, numbers []string, locale string) []api.TrackingResult {
	results := make([]api.TrackingResult, 0, len(numbers))
	for _, number := range numbers {
		result := api.TrackingResult{TrackingNumber: number}
		tracking, err := client.Track(ctx, number, locale)
		if err != nil {
			result.Error = err.Error()
		} else {
			result.Tracking = tracking
		}
		results = append(results, result)
	}
	return results
}

func trackingFailures(results []api.TrackingResult) error {
	failed := 0
	for _, result := range results {
		if result.Error != "" {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("tracking failed for %d of %d shipment(s); see per-number errors in the output", failed, len(results))
	}
	return nil
}

func collectExceptions(results []api.TrackingResult) []api.DeliveryException {
	var exceptions []api.DeliveryException
	for _, result := range results {
		if result.Tracking == nil {
			continue
		}
		if len(result.Tracking.Packages) > 0 {
			for _, pkg := range result.Tracking.Packages {
				trackingNumber := pkg.TrackingNumber
				if trackingNumber == "" {
					trackingNumber = result.TrackingNumber
				}
				for _, event := range pkg.ExceptionEvents {
					exceptions = append(exceptions, api.DeliveryException{TrackingNumber: trackingNumber, Event: event})
				}
			}
			continue
		}
		for _, event := range result.Tracking.ExceptionEvents {
			exceptions = append(exceptions, api.DeliveryException{TrackingNumber: result.TrackingNumber, Event: event})
		}
	}
	return exceptions
}
