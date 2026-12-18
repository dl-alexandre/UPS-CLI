package cli

import (
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/dl-alexandre/UPS-CLI/internal/api"
	"github.com/dl-alexandre/UPS-CLI/internal/config"
)

// RateCmd handles the rate command
type RateCmd struct {
	FromPostal  string `required:"" help:"Origin postal code" name:"from" aliases:"from-postal"`
	ToPostal    string `required:"" help:"Destination postal code" name:"to" aliases:"to-postal"`
	Weight      string `required:"" help:"Package weight" flag:"weight"`
	CountryFrom string `help:"Origin country code (2 letters)" flag:"country-from" default:"US"`
	CountryTo   string `help:"Destination country code (2 letters)" flag:"country-to" default:"US"`
	WeightUnit  string `help:"Weight unit: LBS or KGS" flag:"weight-unit" default:"LBS" enum:"LBS,KGS"`
	Service     string `help:"Service code filter (optional)" flag:"service"`
	Compare     bool   `help:"Compare rates for available UPS services using the Shop operation" flag:"compare"`
	Shipper     string `help:"Shipper postal code (defaults to --from)" flag:"shipper"`
	Format      string `help:"Output format (overrides global)" kong:"-"`
	Raw         bool   `help:"Output raw JSON response" flag:"raw"`
}

func (c *RateCmd) Run(globals *Globals) error {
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

	// Log environment in verbose mode
	if globals.Verbose {
		fmt.Fprintf(os.Stderr, "Environment: %s\n", upsConfig.Env)
		fmt.Fprintf(os.Stderr, "Base URL: %s\n", upsConfig.BaseURL)
		fmt.Fprintf(os.Stderr, "From: %s, %s -> To: %s, %s\n", c.FromPostal, c.CountryFrom, c.ToPostal, c.CountryTo)
		fmt.Fprintf(os.Stderr, "Weight: %s %s\n", c.Weight, c.WeightUnit)
	}

	// Build rate request
	req, err := api.NewRateRequest(
		c.FromPostal,
		c.ToPostal,
		c.Shipper,
		c.CountryFrom,
		c.CountryTo,
		c.Weight,
		c.WeightUnit,
		c.Service,
	)
	if err != nil {
		return fmt.Errorf("failed to build rate request: %w", err)
	}

	// Execute rate request
	ctx := context.Background()
	locale := upsConfig.Locale
	if locale == "" {
		locale = "en_US"
	}

	if c.Raw {
		var body []byte
		var err error
		if c.Compare {
			body, err = client.CompareRatesRaw(ctx, req, locale)
		} else {
			body, err = client.RateRaw(ctx, req, locale)
		}
		if err != nil {
			return fmt.Errorf("rate request failed: %w", err)
		}
		_, err = fmt.Fprintln(os.Stdout, string(body))
		return err
	}

	var response *api.RateResponse
	if c.Compare {
		response, err = client.CompareRates(ctx, req, locale)
	} else {
		response, err = client.Rate(ctx, req, locale)
	}
	if err != nil {
		return fmt.Errorf("rate request failed: %w", err)
	}
	if c.Compare {
		sortRatesByCost(response)
	}

	// Format output
	format := c.Format
	if format == "" {
		format = globals.Format
	}

	printer := globals.GetPrinter()
	return printer.PrintRate(response, format)
}

// validate validates all rate command inputs
func (c *RateCmd) validate() error {
	// Validate weight is positive number
	weight, err := strconv.ParseFloat(c.Weight, 64)
	if err != nil {
		return fmt.Errorf("invalid weight: %s (must be a number)", c.Weight)
	}
	if math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 {
		return fmt.Errorf("weight must be greater than 0")
	}

	// Validate postal codes are non-empty
	if err := validatePostalCode(c.FromPostal, "origin"); err != nil {
		return err
	}
	if err := validatePostalCode(c.ToPostal, "destination"); err != nil {
		return err
	}

	// Validate country codes are 2 letters
	if !isValidCountryCode(c.CountryFrom) {
		return fmt.Errorf("invalid origin country code: %s (must be 2 letters)", c.CountryFrom)
	}
	if !isValidCountryCode(c.CountryTo) {
		return fmt.Errorf("invalid destination country code: %s (must be 2 letters)", c.CountryTo)
	}

	// Validate weight unit
	unit := strings.ToUpper(c.WeightUnit)
	if unit != "LBS" && unit != "KGS" {
		return fmt.Errorf("invalid weight unit: %s (must be LBS or KGS)", c.WeightUnit)
	}

	// Service code is optional passthrough
	// If provided, we'll validate it's not empty
	if c.Service != "" && strings.TrimSpace(c.Service) == "" {
		return fmt.Errorf("service code cannot be empty if provided")
	}
	if c.Service != "" {
		for _, r := range c.Service {
			if r < '0' || r > '9' {
				return fmt.Errorf("invalid service code: %q (must contain only digits)", c.Service)
			}
		}
	}
	if c.Compare && c.Service != "" {
		return fmt.Errorf("--compare cannot be combined with --service; comparison requests all available UPS services")
	}

	return nil
}

// isValidCountryCode checks if a string is a valid 2-letter country code
func isValidCountryCode(code string) bool {
	if len(code) != 2 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if (code[i] >= 'A' && code[i] <= 'Z') || (code[i] >= 'a' && code[i] <= 'z') {
			continue
		}
		return false
	}
	return true
}

func validatePostalCode(postal, label string) error {
	postal = strings.TrimSpace(postal)
	if postal == "" {
		return fmt.Errorf("%s postal code cannot be empty", label)
	}
	if len(postal) > 16 {
		return fmt.Errorf("invalid %s postal code: maximum length is 16 characters", label)
	}
	for _, r := range postal {
		if unicode.IsControl(r) {
			return fmt.Errorf("invalid %s postal code: control characters are not allowed", label)
		}
	}
	return nil
}

func rateAmount(shipment api.RatedShipment) (float64, bool) {
	value := shipment.TotalCharges.MonetaryValue
	if shipment.NegotiatedRateCharges != nil && shipment.NegotiatedRateCharges.TotalCharge.MonetaryValue != "" {
		value = shipment.NegotiatedRateCharges.TotalCharge.MonetaryValue
	}
	if value == "" && len(shipment.RatedShipmentDetails) > 0 {
		value = shipment.RatedShipmentDetails[0].TotalCharges.MonetaryValue
	}
	amount, err := strconv.ParseFloat(value, 64)
	return amount, err == nil && !math.IsNaN(amount) && !math.IsInf(amount, 0)
}

func sortRatesByCost(response *api.RateResponse) {
	if response == nil {
		return
	}
	sort.SliceStable(response.RateResponse.RatedShipment, func(i, j int) bool {
		left, leftOK := rateAmount(response.RateResponse.RatedShipment[i])
		right, rightOK := rateAmount(response.RateResponse.RatedShipment[j])
		if leftOK != rightOK {
			return leftOK
		}
		return leftOK && left < right
	})
}
