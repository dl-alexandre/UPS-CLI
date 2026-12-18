package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/dl-alexandre/UPS-CLI/internal/config"
)

func TestGlobals_AfterApply(t *testing.T) {
	tests := []struct {
		name    string
		globals Globals
		wantErr bool
	}{
		{
			name:    "empty globals - no initialization",
			globals: Globals{
				// Empty - should skip initialization
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.globals.AfterApply()
			if (err != nil) != tt.wantErr {
				t.Errorf("AfterApply() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestGlobals_ShouldUseColor(t *testing.T) {
	g := &Globals{}

	// This will depend on the test environment
	// Just ensure it doesn't panic
	_ = g.ShouldUseColor()
}

func TestListCmd_Validation(t *testing.T) {
	cmd := &ListCmd{
		Limit:  10,
		Offset: 0,
		Format: "json",
	}

	if cmd.Limit < 1 {
		t.Error("limit should be at least 1")
	}

	if cmd.Offset < 0 {
		t.Error("offset should not be negative")
	}

	validFormats := []string{"table", "json", "markdown"}
	found := false
	for _, f := range validFormats {
		if f == cmd.Format {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("format %s is not valid", cmd.Format)
	}
}

func TestGetCmd_Validation(t *testing.T) {
	cmd := &GetCmd{
		ID:     "test-id",
		Format: "json",
	}

	if cmd.ID == "" {
		t.Error("ID should not be empty")
	}

	validFormats := []string{"table", "json", "markdown"}
	found := false
	for _, f := range validFormats {
		if f == cmd.Format {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("format %s is not valid", cmd.Format)
	}
}

func TestSearchCmd_Validation(t *testing.T) {
	cmd := &SearchCmd{
		Query:  "test query",
		Limit:  5,
		Format: "table",
	}

	if cmd.Query == "" {
		t.Error("query should not be empty")
	}

	if cmd.Limit < 1 {
		t.Error("limit should be at least 1")
	}
}

func TestBashCompletionRegistersCommands(t *testing.T) {
	var output bytes.Buffer
	parser, err := kong.New(&CLI{}, kong.Name("ups"), kong.Writers(&output, &output), kong.Vars{"version": "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := parser.Parse([]string{"completion", "bash"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ctx.Run(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "complete -") || !strings.Contains(output.String(), "version") {
		t.Fatalf("missing completion registration: %s", output.String())
	}
}

func TestGenericCommandsReturnErrorsWithoutClient(t *testing.T) {
	globals := &Globals{Format: "json"}
	tests := []struct {
		name string
		run  func() error
	}{
		{"list", func() error { return (&ListCmd{Limit: 20}).Run(globals) }},
		{"get", func() error { return (&GetCmd{ID: "123"}).Run(globals) }},
		{"search", func() error { return (&SearchCmd{Query: "package", Limit: 10}).Run(globals) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.run()
			if err == nil || !strings.Contains(err.Error(), "generic example API") {
				t.Fatalf("command error = %v, want actionable nil-client error", err)
			}
		})
	}
}

func TestTrackingInputsReadsFileAndValidatesBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tracking.txt")
	contents := "# today's pickups\n 1Z999AA10123456784 \n\n1Z999AA10234567895\n"
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	numbers, err := trackingInputs(nil, path)
	if err != nil {
		t.Fatalf("trackingInputs() error = %v", err)
	}
	if len(numbers) != 2 || numbers[0] != "1Z999AA10123456784" || numbers[1] != "1Z999AA10234567895" {
		t.Fatalf("trackingInputs() = %#v", numbers)
	}
	if _, err := trackingInputs([]string{"1Z999AA10123456784"}, path); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate input error = %v, want duplicate validation", err)
	}
	if _, err := trackingInputs([]string{"1234567/other"}, ""); err == nil {
		t.Fatal("trackingInputs() accepted a path separator")
	}
}

func TestTrackCommandAcceptsMultiplePositionalNumbers(t *testing.T) {
	var root CLI
	parser, err := kong.New(&root, kong.Name("ups"))
	if err != nil {
		t.Fatalf("kong.New() error = %v", err)
	}
	_, err = parser.Parse([]string{"track", "1Z999AA10123456784", "1Z999AA10234567895"})
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(root.Track.TrackingNumbers) != 2 {
		t.Fatalf("parsed tracking numbers = %#v", root.Track.TrackingNumbers)
	}
}

func TestShipCreateRequiresBothProductionConfirmations(t *testing.T) {
	base := ShipCmd{
		FromPostal: "90210", ToPostal: "10001", CountryFrom: "US", CountryTo: "US",
		Weight: "5", WeightUnit: "LBS", AccountNumber: "123456", RequestID: "shipment-1",
		LabelFormat: "PDF", Create: true,
	}
	for _, environment := range []struct{ name, env, baseURL string }{
		{name: "production", env: "production", baseURL: "https://example.invalid/api"},
		{name: "unknown environment", env: "custom-production-name", baseURL: "https://example.invalid/api"},
		{name: "sandbox name with production URL", env: "sandbox", baseURL: "https://onlinetools.ups.com/api"},
	} {
		t.Run(environment.name, func(t *testing.T) {
			globals := &Globals{Config: &config.Config{UPS: config.UPSConfig{
				ClientID: "client", ClientSecret: "secret", Env: environment.env, BaseURL: environment.baseURL,
			}}}
			cmd := base
			err := cmd.Run(globals)
			if err == nil || !strings.Contains(err.Error(), "--confirm-production") {
				t.Fatalf("Run() error = %v, want production confirmation requirement", err)
			}
			cmd.ConfirmProduction = true
			err = cmd.Run(globals)
			if err == nil || !strings.Contains(err.Error(), "--confirm-charge") {
				t.Fatalf("Run() error = %v, want independent charge confirmation requirement", err)
			}
		})
	}
}

func TestIsOfficialSandbox(t *testing.T) {
	if !isOfficialSandbox("sandbox", "https://wwwcie.ups.com/api/") {
		t.Fatal("official sandbox URL should be recognized")
	}
	if isOfficialSandbox("sandbox", "https://onlinetools.ups.com/api") {
		t.Fatal("production URL must not be treated as sandbox")
	}
	if isOfficialSandbox("typo", "https://wwwcie.ups.com/api") {
		t.Fatal("unknown environment must not be treated as sandbox")
	}
}

func TestShipValidationRejectsNonFiniteWeightAndUnsafeRequestID(t *testing.T) {
	cmd := ShipCmd{FromPostal: "90210", ToPostal: "10001", CountryFrom: "US", CountryTo: "US", Weight: "NaN", WeightUnit: "LBS", LabelFormat: "PDF"}
	if err := cmd.validate(); err == nil {
		t.Fatal("validate() accepted NaN weight")
	}
	cmd.Weight = "5"
	cmd.RequestID = "id\nunsafe"
	if err := cmd.validate(); err == nil || !strings.Contains(err.Error(), "request ID") {
		t.Fatalf("validate() error = %v, want request ID validation", err)
	}
}
