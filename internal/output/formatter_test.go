package output

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/dl-alexandre/UPS-CLI/internal/api"
)

func TestPrintTrackingResultsJSONWritesOneDocumentToStdout(t *testing.T) {
	output := captureStdout(t, func() error {
		return NewPrinter("json", false).PrintTrackingResults([]api.TrackingResult{
			{TrackingNumber: "1Z999AA10123456784", Error: "not found"},
		}, "json")
	})
	var got []api.TrackingResult
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v; output=%q", err, output)
	}
	if len(got) != 1 || got[0].Error != "not found" {
		t.Fatalf("decoded results = %#v", got)
	}
	if strings.Contains(output, "\x1b[") {
		t.Fatalf("JSON output contains terminal color codes: %q", output)
	}
}

func TestPrintExceptionReportJSONIncludesResultsAndExceptions(t *testing.T) {
	output := captureStdout(t, func() error {
		return NewPrinter("json", false).PrintExceptionReport(
			[]api.TrackingResult{{TrackingNumber: "1Z999AA10123456784"}},
			[]api.DeliveryException{{TrackingNumber: "1Z999AA10123456784", Event: api.ShipmentEvent{Type: "X", Description: "Weather delay"}}},
			"json",
		)
	})
	var got struct {
		Results    []api.TrackingResult    `json:"results"`
		Exceptions []api.DeliveryException `json:"exceptions"`
	}
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v; output=%q", err, output)
	}
	if len(got.Results) != 1 || len(got.Exceptions) != 1 || got.Exceptions[0].Event.Type != "X" {
		t.Fatalf("decoded exception report = %#v", got)
	}
}

func captureStdout(t *testing.T, run func() error) string {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = write
	runErr := run()
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stdout = old
	if runErr != nil {
		t.Fatalf("printer returned error: %v", runErr)
	}
	data, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	if err := read.Close(); err != nil {
		t.Fatal(err)
	}
	return string(data)
}
