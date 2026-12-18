package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrackDecodesUPSResponseAndExceptionActivities(t *testing.T) {
	const trackingNumber = "1Z999AA10123456784"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/track/v1/details/"+trackingNumber {
			t.Errorf("unexpected tracking request: %s %s", r.Method, r.URL.String())
		}
		if r.URL.Query().Get("locale") != "en_US" {
			t.Errorf("locale = %q, want en_US", r.URL.Query().Get("locale"))
		}
		if r.Header.Get("transId") == "" || r.Header.Get("transactionSrc") != "ups-cli" {
			t.Errorf("missing UPS transaction headers: transId=%q source=%q", r.Header.Get("transId"), r.Header.Get("transactionSrc"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"trackResponse":{"shipment":[{"inquiryNumber":"1Z999AA10123456784","package":[{"trackingNumber":"1Z999AA10123456784","currentStatus":{"code":"EX","description":"Weather delay","simplifiedTextDescription":"Exception","statusCode":"029"},"service":{"code":" Ground ","description":"UPS Ground"},"deliveryDate":[{"type":"EDD","date":"20261218"}],"activity":[{"date":"20261217","time":"093015","location":{"address":{"city":"Seattle","stateProvince":"WA","countryCode":"US"}},"status":{"type":"X","code":"WX","description":"Weather delay"}},{"date":"20261217","time":"060000","status":{"type":"I","code":"AR","description":"Arrived at facility"}}]}]}]}}`))
	}))
	defer server.Close()

	client := NewClient(ClientOptions{BaseURL: server.URL + "/api", Timeout: 5})
	got, err := client.Track(context.Background(), trackingNumber, "en_US")
	if err != nil {
		t.Fatalf("Track() error = %v", err)
	}
	if got.TrackingNumber != trackingNumber || got.StatusDesc != "Exception" {
		t.Fatalf("unexpected tracking summary: %+v", got)
	}
	if got.ScheduledDate != "2026-12-18" {
		t.Errorf("scheduled date = %q, want 2026-12-18", got.ScheduledDate)
	}
	if got.PackageCount != 1 || len(got.ShipmentEvents) != 2 || len(got.ExceptionEvents) != 1 {
		t.Fatalf("package/events/exceptions = %d/%d/%d", got.PackageCount, len(got.ShipmentEvents), len(got.ExceptionEvents))
	}
	if got.ExceptionEvents[0].Type != "X" || got.ExceptionEvents[0].Location != "Seattle, WA, US" {
		t.Errorf("exception event decoded incorrectly: %+v", got.ExceptionEvents[0])
	}
}

func TestTrackRejectsUnsafeTrackingNumber(t *testing.T) {
	client := NewClient(ClientOptions{BaseURL: "https://example.invalid", Timeout: 1})
	if _, err := client.Track(context.Background(), "1234567/other", "en_US"); err == nil {
		t.Fatal("Track() accepted a path separator in a tracking number")
	}
}

func TestCompareRatesUsesShopOperation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/rating/v1/Shop" {
			t.Errorf("unexpected rating request: %s %s", r.Method, r.URL.String())
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if _, ok := body["RateRequest"]; !ok {
			t.Errorf("rate request envelope missing: %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"RateResponse":{"RatedShipment":[{"Service":{"Code":"03","Description":"UPS Ground"},"TotalCharges":{"CurrencyCode":"USD","MonetaryValue":"10.50"}}]}}`))
	}))
	defer server.Close()

	req, err := NewRateRequest("90210", "10001", "", "US", "US", "5", "LBS", "")
	if err != nil {
		t.Fatalf("NewRateRequest() error = %v", err)
	}
	client := NewClient(ClientOptions{BaseURL: server.URL + "/api", Timeout: 5})
	got, err := client.CompareRates(context.Background(), req, "en_US")
	if err != nil {
		t.Fatalf("CompareRates() error = %v", err)
	}
	if len(got.RateResponse.RatedShipment) != 1 || got.RateResponse.RatedShipment[0].TotalCharges.MonetaryValue != "10.50" {
		t.Fatalf("unexpected rates: %+v", got.RateResponse.RatedShipment)
	}
}

func TestShipCreateSendsShipmentBodyAndReturnsTransactionID(t *testing.T) {
	var requestTransactionID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/ship/v1/shipments" {
			t.Errorf("unexpected shipment request: %s %s", r.Method, r.URL.String())
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode shipment request body: %v", err)
		}
		if _, ok := body["ShipmentRequest"]; !ok {
			t.Errorf("ShipmentRequest envelope missing: %#v", body)
		}
		if r.Header.Get("transId") == "" || r.Header.Get("transactionSrc") != "ups-cli" {
			t.Errorf("missing transaction headers: transId=%q source=%q", r.Header.Get("transId"), r.Header.Get("transactionSrc"))
		}
		requestTransactionID = r.Header.Get("transId")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ShipmentResponse":{"Response":{"ResponseStatus":{"Code":"1","Description":"Success"}},"ShipmentResults":{}}}`))
	}))
	defer server.Close()

	req, err := NewShipmentRequest("90210", "10001", "", "US", "US", "5", "LBS", "03", "123456")
	if err != nil {
		t.Fatalf("NewShipmentRequest() error = %v", err)
	}
	client := NewClient(ClientOptions{BaseURL: server.URL + "/api", Timeout: 5})
	result, err := client.ShipCreateWithTransId(context.Background(), req, "en_US")
	if err != nil {
		t.Fatalf("ShipCreateWithTransId() error = %v", err)
	}
	if result.TransId == "" {
		t.Fatal("ShipCreateWithTransId() returned an empty transaction ID")
	}
	if result.TransId != requestTransactionID {
		t.Fatalf("returned transaction ID %q does not match request header %q", result.TransId, requestTransactionID)
	}
}
