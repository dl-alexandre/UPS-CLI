package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/dl-alexandre/UPS-CLI/internal/api"
	"github.com/dl-alexandre/UPS-CLI/internal/config"
)

// ShipCmd handles the ship command
type ShipCmd struct {
	// Address fields
	FromPostal  string `required:"" help:"Origin postal code" name:"from" aliases:"from-postal"`
	ToPostal    string `required:"" help:"Destination postal code" name:"to" aliases:"to-postal"`
	Shipper     string `help:"Shipper postal code (defaults to --from)" flag:"shipper"`
	CountryFrom string `help:"Origin country code (2 letters)" flag:"country-from" default:"US"`
	CountryTo   string `help:"Destination country code (2 letters)" flag:"country-to" default:"US"`

	// Package fields
	Weight     string `required:"" help:"Package weight" flag:"weight"`
	WeightUnit string `help:"Weight unit: LBS or KGS" flag:"weight-unit" default:"LBS" enum:"LBS,KGS"`

	// Service and billing
	Service       string `help:"Service code" flag:"service"`
	AccountNumber string `help:"UPS account number for billing" name:"account" aliases:"account-number"`

	// Idempotency
	RequestID string `help:"Unique request ID for idempotency. Sent to UPS as transaction reference. May help detect duplicates but UPS may still create duplicates on ambiguous failures." flag:"request-id"`

	// Label output
	LabelFormat string `help:"Label format: PDF, ZPL" flag:"label-format" enum:"PDF,ZPL" default:"PDF"`
	LabelOut    string `help:"Label output file path (use - for stdout with ZPL only)" flag:"label-out"`
	LabelForce  bool   `help:"Overwrite existing label file" name:"force" aliases:"label-force"`

	// Control flags
	Validate bool `help:"Validate shipment only (do not create)" flag:"validate"`
	Create   bool `help:"Create shipment and generate label" flag:"create"`

	// Production confirmations (required when UPS_ENV=production and --create)
	ConfirmProduction bool `help:"Confirm production environment" flag:"confirm-production"`
	ConfirmCharge     bool `help:"Confirm charges will be applied" flag:"confirm-charge"`

	Format string `help:"Output format (overrides global)" kong:"-"`
	Raw    bool   `help:"Output raw JSON response" flag:"raw"`
}

func (c *ShipCmd) Run(globals *Globals) error {
	// Validate mode selection
	if c.Validate && c.Create {
		return fmt.Errorf("cannot use both --validate and --create")
	}
	if !c.Validate && !c.Create {
		return fmt.Errorf("must specify either --validate or --create")
	}

	// Validate inputs
	if err := c.validate(); err != nil {
		return err
	}

	// Get config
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
			return fmt.Errorf("failed to load config: %w", err)
		}
		globals.Config = cfg
	}

	upsConfig := globals.Config.UPS
	if upsConfig.ClientID == "" || upsConfig.ClientSecret == "" {
		return fmt.Errorf("UPS credentials not configured. Set UPS_CLIENT_ID and UPS_CLIENT_SECRET environment variables, or configure in config file")
	}

	// Check production confirmations for create
	// Treat every non-sandbox value as production. A typo or future environment
	// name must never disable the two independent charge confirmations.
	if c.Create && !isOfficialSandbox(upsConfig.Env, upsConfig.BaseURL) {
		if !c.ConfirmProduction {
			return fmt.Errorf("creating a shipment outside the UPS sandbox requires --confirm-production")
		}
		if !c.ConfirmCharge {
			return fmt.Errorf("creating a shipment outside the UPS sandbox requires --confirm-charge")
		}
	}

	// Check request-id for create (idempotency)
	if c.Create && c.RequestID == "" {
		return fmt.Errorf("--create requires --request-id for idempotency")
	}
	if c.Create && strings.TrimSpace(c.AccountNumber) == "" {
		return fmt.Errorf("--create requires --account so UPS can bill the intended account")
	}

	// Log environment in verbose mode
	if globals.Verbose {
		fmt.Fprintf(os.Stderr, "Environment: %s\n", upsConfig.Env)
		fmt.Fprintf(os.Stderr, "Base URL: %s\n", upsConfig.BaseURL)
		fmt.Fprintf(os.Stderr, "From: %s, %s -> To: %s, %s\n", c.FromPostal, c.CountryFrom, c.ToPostal, c.CountryTo)
		fmt.Fprintf(os.Stderr, "Weight: %s %s\n", c.Weight, c.WeightUnit)
		if c.Validate {
			fmt.Fprintf(os.Stderr, "Mode: Validate only\n")
		}
		if c.Create {
			fmt.Fprintf(os.Stderr, "Mode: Create shipment\n")
			fmt.Fprintf(os.Stderr, "Request ID: %s\n", c.RequestID)
		}
	}

	// Create token provider
	tokenProvider := api.NewTokenProvider(
		upsConfig.ClientID,
		upsConfig.ClientSecret,
		upsConfig.Env,
		upsConfig.BaseURL,
		globals.Config.GetCacheDir(),
	)

	// Create API client
	timeout := globals.Config.API.Timeout
	if timeout <= 0 {
		timeout = 30
	}
	client := api.NewClient(api.ClientOptions{
		BaseURL: upsConfig.BaseURL,
		Timeout: timeout,
		Verbose: globals.Verbose,
		Debug:   globals.Debug,
	})
	client.SetTokenProvider(tokenProvider)

	// Build shipment request
	req, err := api.NewShipmentRequest(
		c.FromPostal,
		c.ToPostal,
		c.Shipper,
		c.CountryFrom,
		c.CountryTo,
		c.Weight,
		c.WeightUnit,
		c.Service,
		c.AccountNumber,
	)
	if err != nil {
		return fmt.Errorf("failed to build shipment request: %w", err)
	}

	// Set request ID for idempotency if creating
	if c.Create && c.RequestID != "" {
		if req.ShipmentRequest != nil && req.ShipmentRequest.Request != nil && req.ShipmentRequest.Request.TransactionReference != nil {
			req.ShipmentRequest.Request.TransactionReference.TransactionIdentifier = c.RequestID
		}
	}

	// Execute
	ctx := context.Background()
	locale := upsConfig.Locale
	if locale == "" {
		locale = "en_US"
	}

	if c.Validate {
		return c.runValidate(ctx, client, req, locale, globals)
	}

	return c.runCreate(ctx, client, req, locale, globals)
}

func isOfficialSandbox(environment, baseURL string) bool {
	if !strings.EqualFold(strings.TrimSpace(environment), "sandbox") {
		return false
	}
	return strings.EqualFold(strings.TrimRight(strings.TrimSpace(baseURL), "/"), config.UPSSandboxURL)
}

// runValidate handles validation mode
func (c *ShipCmd) runValidate(ctx context.Context, client *api.Client, req *api.ShipmentRequest, locale string, globals *Globals) error {
	if c.Raw {
		body, err := client.ShipValidateRaw(ctx, req, locale)
		if err != nil {
			return fmt.Errorf("validation failed: %w", err)
		}
		_, err = fmt.Fprintln(os.Stdout, string(body))
		return err
	}

	response, err := client.ShipValidate(ctx, req, locale)
	if err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	// Print validation result
	format := c.Format
	if format == "" {
		format = globals.Format
	}

	printer := globals.GetPrinter()
	return printer.PrintShipmentValidation(response, format)
}

// runCreate handles create mode
func (c *ShipCmd) runCreate(ctx context.Context, client *api.Client, req *api.ShipmentRequest, locale string, globals *Globals) error {
	var response *api.ShipmentResponse
	var body []byte
	var transId string
	var err error

	if c.Raw {
		body, err = client.ShipCreateRaw(ctx, req, locale)
		if err != nil {
			return c.handleCreateError(err, transId)
		}
		if _, err := fmt.Fprintln(os.Stdout, string(body)); err != nil {
			return err
		}
	} else {
		result, err := client.ShipCreateWithTransId(ctx, req, locale)
		if err != nil {
			return c.handleCreateError(err, transId)
		}
		response = result.Response
		transId = result.TransId

		// Print creation result (always show alerts for create)
		format := c.Format
		if format == "" {
			format = globals.Format
		}

		printer := globals.GetPrinter()
		if err := printer.PrintShipmentCreate(response, format); err != nil {
			return err
		}
	}

	// Print success summary
	if response != nil && response.ShipmentResponse.ShipmentResults != nil {
		results := response.ShipmentResponse.ShipmentResults
		if len(results.PackageResults) > 0 {
			pkg := results.PackageResults[0]
			if pkg.TrackingNumber != "" {
				fmt.Fprintf(os.Stderr, "Tracking Number: %s\n", pkg.TrackingNumber)
			}
		}
	}
	fmt.Fprintf(os.Stderr, "Request ID: %s\n", c.RequestID)
	fmt.Fprintf(os.Stderr, "Transaction ID: %s\n", transId)

	// Print any alerts
	if response != nil {
		alerts := response.ShipmentResponse.Response.Alert
		if len(alerts) > 0 {
			fmt.Fprintln(os.Stderr, "\nAlerts:")
			for _, alert := range alerts {
				fmt.Fprintf(os.Stderr, "  ⚠ [%s] %s\n", alert.Code, alert.Description)
			}
		}
	}

	// Handle label output for create
	if c.Create {
		if c.Raw {
			// Parse from raw body to extract label
			var resp api.ShipmentResponse
			if err := json.Unmarshal(body, &resp); err != nil {
				return fmt.Errorf("failed to parse response for label: %w", err)
			}
			response = &resp
		}

		// Extract and write label
		if err := c.writeLabel(response); err != nil {
			return fmt.Errorf("failed to write label: %w", err)
		}
	}

	return nil
}

// writeLabel extracts and writes the shipping label to file atomically
// Uses temp file + fsync + rename to avoid partial files
// Supports PDF (base64) and ZPL (plain text) formats
func (c *ShipCmd) writeLabel(response *api.ShipmentResponse) error {
	if response == nil || response.ShipmentResponse.ShipmentResults == nil {
		return fmt.Errorf("no shipment results in response")
	}

	results := response.ShipmentResponse.ShipmentResults
	if len(results.PackageResults) == 0 {
		return fmt.Errorf("no package results in response")
	}

	// Get the first package's label
	pkg := results.PackageResults[0]
	if pkg.ShippingLabel == nil {
		return fmt.Errorf("no label data in response")
	}

	// Determine output path
	outputPath := c.LabelOut
	if outputPath == "" {
		// Default to tracking number as filename
		ext := strings.ToLower(c.LabelFormat)
		if pkg.TrackingNumber != "" {
			outputPath = fmt.Sprintf("%s.%s", pkg.TrackingNumber, ext)
		} else {
			outputPath = fmt.Sprintf("label.%s", ext)
		}
	}

	// Handle stdout output for ZPL only
	if outputPath == "-" {
		if strings.ToUpper(c.LabelFormat) != "ZPL" {
			return fmt.Errorf("stdout output (-) only allowed for ZPL format, not %s", c.LabelFormat)
		}
		// ZPL is safe to print to stdout
		if pkg.ShippingLabel.GraphicImage == "" {
			return fmt.Errorf("no ZPL label data in response")
		}
		_, err := fmt.Fprintln(os.Stdout, pkg.ShippingLabel.GraphicImage)
		return err
	}

	// Security: prevent directory traversal
	cleanPath := filepath.Clean(outputPath)
	if strings.Contains(cleanPath, "..") {
		return fmt.Errorf("invalid label path: directory traversal not allowed")
	}

	// Check if file exists and --force not set
	if !c.LabelForce {
		if _, err := os.Stat(cleanPath); err == nil {
			return fmt.Errorf("label file already exists: %s (use --force to overwrite)", cleanPath)
		}
	}

	// Ensure directory exists
	dir := filepath.Dir(cleanPath)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}
	}

	var labelData []byte
	var err error

	// Handle different label formats
	format := strings.ToUpper(c.LabelFormat)
	switch format {
	case "PDF":
		// PDF is base64 encoded
		if pkg.ShippingLabel.GraphicImage == "" {
			return fmt.Errorf("no PDF label data in response")
		}
		labelData, err = base64.StdEncoding.DecodeString(pkg.ShippingLabel.GraphicImage)
		if err != nil {
			return fmt.Errorf("failed to decode PDF label data: %w", err)
		}
	case "ZPL":
		// ZPL is plain text
		if pkg.ShippingLabel.GraphicImage == "" {
			return fmt.Errorf("no ZPL label data in response")
		}
		labelData = []byte(pkg.ShippingLabel.GraphicImage)
	default:
		return fmt.Errorf("unsupported label format: %s", c.LabelFormat)
	}

	// Atomic write: temp file -> fsync -> rename
	tempPath := cleanPath + ".tmp"

	// Write to temp file with restrictive permissions
	if err := os.WriteFile(tempPath, labelData, 0600); err != nil {
		return fmt.Errorf("failed to write temp label file: %w", err)
	}

	// Sync to disk to ensure data is written
	if file, err := os.Open(tempPath); err == nil {
		_ = file.Sync()
		_ = file.Close()
	}

	// Atomic rename
	if err := os.Rename(tempPath, cleanPath); err != nil {
		// Clean up temp file on error
		_ = os.Remove(tempPath)
		return fmt.Errorf("failed to finalize label file: %w", err)
	}

	fmt.Fprintf(os.Stderr, "Label written to: %s\n", cleanPath)
	return nil
}

// handleCreateError handles shipment creation errors with special guidance
// for ambiguous failures that may have succeeded server-side
// transId is included for UPS support ticket reference
func (c *ShipCmd) handleCreateError(err error, transId string) error {
	errStr := err.Error()

	// Detect ambiguous errors (network timeouts, connection resets, etc.)
	// These may have been processed by UPS even though we got an error
	ambiguousIndicators := []string{
		"timeout",
		"connection reset",
		"no such host",
		"i/o timeout",
		"context deadline exceeded",
		"EOF",
		"connection refused",
	}

	for _, indicator := range ambiguousIndicators {
		if containsIgnoreCase(errStr, indicator) {
			// Build the error message without %w in Sprintf
			baseMsg := fmt.Sprintf(`shipment creation failed: %s

⚠️  WARNING: This error may indicate the request was processed by UPS before the connection failed.

DO NOT retry with a new --request-id. Instead:
  1. Check your UPS account for the shipment
  2. If not found, retry with the SAME --request-id: %q
  3. If found, download the label from your UPS account

The shipment may have been created with charges applied.`, err.Error(), c.RequestID)

			if transId != "" {
				baseMsg += fmt.Sprintf("\n\nTransaction ID for UPS support: %s", transId)
			}

			return fmt.Errorf("%s", baseMsg)
		}
	}

	return fmt.Errorf("shipment creation failed: %w", err)
}

func containsIgnoreCase(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

// validate validates all ship command inputs
func (c *ShipCmd) validate() error {
	// Validate postal codes are non-empty
	if isBlank(c.FromPostal) {
		return fmt.Errorf("origin postal code cannot be empty")
	}
	if isBlank(c.ToPostal) {
		return fmt.Errorf("destination postal code cannot be empty")
	}

	// Validate country codes are 2 letters
	if !isValidCountryCode(c.CountryFrom) {
		return fmt.Errorf("invalid origin country code: %s (must be 2 letters)", c.CountryFrom)
	}
	if !isValidCountryCode(c.CountryTo) {
		return fmt.Errorf("invalid destination country code: %s (must be 2 letters)", c.CountryTo)
	}

	// Validate weight
	if isBlank(c.Weight) {
		return fmt.Errorf("weight is required")
	}
	weight, err := strconv.ParseFloat(strings.TrimSpace(c.Weight), 64)
	if err != nil || math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 {
		return fmt.Errorf("invalid weight %q: must be a finite number greater than 0", c.Weight)
	}

	// Validate weight unit
	unit := toUpper(c.WeightUnit)
	if unit != "LBS" && unit != "KGS" {
		return fmt.Errorf("invalid weight unit: %s (must be LBS or KGS)", c.WeightUnit)
	}
	if err := validatePostalCode(c.FromPostal, "origin"); err != nil {
		return err
	}
	if err := validatePostalCode(c.ToPostal, "destination"); err != nil {
		return err
	}
	if c.Service != "" && !isASCIIDigits(c.Service) {
		return fmt.Errorf("invalid service code %q: must contain only digits", c.Service)
	}
	if c.AccountNumber != "" && !isASCIIDigits(c.AccountNumber) {
		return fmt.Errorf("invalid UPS account number: must contain only digits")
	}
	if c.RequestID != "" {
		if len(c.RequestID) > 64 || !isSafeRequestID(c.RequestID) {
			return fmt.Errorf("invalid request ID: use 1 to 64 letters, digits, periods, underscores, or hyphens")
		}
	}
	if c.LabelFormat != "PDF" && c.LabelFormat != "ZPL" {
		return fmt.Errorf("invalid label format %q (must be PDF or ZPL)", c.LabelFormat)
	}

	return nil
}

func isASCIIDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func isSafeRequestID(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') ||
			(b >= '0' && b <= '9') || b == '.' || b == '_' || b == '-' {
			continue
		}
		return false
	}
	return true
}

func isBlank(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func toUpper(s string) string {
	result := make([]rune, len(s))
	for i, r := range s {
		result[i] = unicode.ToUpper(r)
	}
	return string(result)
}
