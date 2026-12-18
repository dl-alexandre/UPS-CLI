package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dl-alexandre/UPS-CLI/internal/api"
)

func TestTrackNumbersKeepsPartialResultsAndExceptionDetails(t *testing.T) {
	const goodNumber = "1Z999AA10123456784"
	const missingNumber = "1Z999AA10234567895"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, missingNumber) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"response":{"errors":[{"code":"404","message":"Shipment not found"}]}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"trackResponse":{"shipment":[{"inquiryNumber":"1Z999AA10123456784","package":[{"trackingNumber":"1Z999AA10123456784","currentStatus":{"code":"EX","description":"Weather delay","simplifiedTextDescription":"Exception","statusCode":"029"},"activity":[{"date":"20261217","time":"093015","status":{"type":"X","code":"WX","description":"Weather delay"}}]}]}]}}`)
	}))
	defer server.Close()

	client := api.NewClient(api.ClientOptions{BaseURL: server.URL, Timeout: 5})
	results := trackNumbers(context.Background(), client, []string{goodNumber, missingNumber}, "en_US")
	if len(results) != 2 || results[0].Tracking == nil || results[0].Error != "" {
		t.Fatalf("successful tracking result was lost: %#v", results)
	}
	if results[1].Tracking != nil || !strings.Contains(results[1].Error, "Shipment not found") {
		t.Fatalf("missing shipment result = %#v", results[1])
	}
	if err := trackingFailures(results); err == nil || !strings.Contains(err.Error(), "1 of 2") {
		t.Fatalf("trackingFailures() = %v, want partial-failure summary", err)
	}
	exceptions := collectExceptions(results)
	if len(exceptions) != 1 || exceptions[0].TrackingNumber != goodNumber || exceptions[0].Event.Type != "X" {
		t.Fatalf("collected exceptions = %#v", exceptions)
	}
}
