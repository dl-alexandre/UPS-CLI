package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

// ClientOptions contains configuration for the API client
type ClientOptions struct {
	BaseURL string
	Timeout int
	Verbose bool
	Debug   bool
}

// Client is the API client for making HTTP requests
type Client struct {
	client        *resty.Client
	tokenProvider *TokenProvider
	verbose       bool
	debug         bool
}

// NewClient creates a new API client
func NewClient(opts ClientOptions) *Client {
	client := resty.New()
	client.SetBaseURL(opts.BaseURL)
	client.SetTimeout(time.Duration(opts.Timeout) * time.Second)
	client.SetHeader("Accept", "application/json")
	client.SetHeader("User-Agent", "ups-cli/1.0.0")
	client.SetContentLength(true)

	if opts.Debug {
		client.SetDebug(true)
	}

	return &Client{
		client:  client,
		verbose: opts.Verbose,
		debug:   opts.Debug,
	}
}

// SetTokenProvider sets the OAuth token provider for authentication
func (c *Client) SetTokenProvider(provider *TokenProvider) {
	c.tokenProvider = provider
}

// doRequest executes an authenticated HTTP request with retry logic
func (c *Client) doRequest(ctx context.Context, method, url string, body interface{}) (*resty.Response, error) {
	return c.doRequestWithRetry(ctx, method, url, body, DefaultRetryConfig())
}

// doRequestWithRetry executes a request with configurable retry logic
func (c *Client) doRequestWithRetry(ctx context.Context, method, url string, body interface{}, retryCfg RetryConfig) (*resty.Response, error) {
	buildRequest := func() *resty.Request {
		req := c.client.R()

		// Set method and URL
		req.Method = method
		req.URL = url

		// Get fresh OAuth token for each attempt
		if c.tokenProvider != nil {
			token, err := c.tokenProvider.GetToken(ctx)
			if err != nil {
				// Token errors are fatal, not retryable
				req.SetError(fmt.Errorf("authentication failed: %w", err))
				return req
			}
			req.SetAuthToken(token)
		}

		// Set body if provided
		if body != nil {
			req.SetBody(body)
		}

		return req
	}

	resp, err := DoWithRetry(ctx, buildRequest, retryCfg)
	if err != nil {
		return nil, err
	}

	return resp, nil
}

// Tracking types

// TrackingRequest represents a UPS tracking request
type TrackingRequest struct {
	TrackingNumber string `json:"trackingNumber"`
}

// TrackingResponse represents the UPS tracking response
type TrackingResponse struct {
	TrackingNumber  string           `json:"trackingNumber"`
	StatusCode      string           `json:"statusCode"`
	StatusDesc      string           `json:"statusDescription"`
	Service         string           `json:"serviceCode"`
	ServiceDesc     string           `json:"serviceDescription,omitempty"`
	PickupDate      string           `json:"pickupDate,omitempty"`
	ScheduledDate   string           `json:"scheduledDeliveryDate,omitempty"`
	ActualDate      string           `json:"actualDeliveryDate,omitempty"`
	CurrentStatus   *TrackingStatus  `json:"currentStatus,omitempty"`
	PackageCount    int              `json:"packageCount,omitempty"`
	ShipmentEvents  []ShipmentEvent  `json:"shipmentEvents,omitempty"`
	ExceptionEvents []ShipmentEvent  `json:"exceptionEvents,omitempty"`
	Packages        []TrackedPackage `json:"packages,omitempty"`
	Error           *TrackingError   `json:"error,omitempty"`
}

// TrackedPackage contains UPS tracking details for one package in a shipment.
type TrackedPackage struct {
	TrackingNumber  string          `json:"trackingNumber,omitempty"`
	StatusCode      string          `json:"statusCode,omitempty"`
	StatusDesc      string          `json:"statusDescription,omitempty"`
	Service         string          `json:"serviceCode,omitempty"`
	ServiceDesc     string          `json:"serviceDescription,omitempty"`
	PickupDate      string          `json:"pickupDate,omitempty"`
	ScheduledDate   string          `json:"scheduledDeliveryDate,omitempty"`
	ActualDate      string          `json:"actualDeliveryDate,omitempty"`
	CurrentStatus   *TrackingStatus `json:"currentStatus,omitempty"`
	ShipmentEvents  []ShipmentEvent `json:"shipmentEvents,omitempty"`
	ExceptionEvents []ShipmentEvent `json:"exceptionEvents,omitempty"`
}

// TrackingResult is one result from a bulk tracking request. Errors are
// attached to their inquiry number so successful results remain available.
type TrackingResult struct {
	TrackingNumber string            `json:"trackingNumber"`
	Tracking       *TrackingResponse `json:"tracking,omitempty"`
	Error          string            `json:"error,omitempty"`
}

// DeliveryException describes an exception activity for a tracked package.
type DeliveryException struct {
	TrackingNumber string        `json:"trackingNumber"`
	Event          ShipmentEvent `json:"event"`
}

// TrackingStatus represents the current tracking status
type TrackingStatus struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Location    string `json:"location,omitempty"`
	Timestamp   string `json:"timestamp,omitempty"`
}

// ShipmentEvent represents a single tracking event
type ShipmentEvent struct {
	Timestamp   string `json:"timestamp"`
	Type        string `json:"type,omitempty"`
	Code        string `json:"code,omitempty"`
	Description string `json:"description"`
	Location    string `json:"location,omitempty"`
	City        string `json:"city,omitempty"`
	State       string `json:"state,omitempty"`
	Country     string `json:"country,omitempty"`
}

// TrackingError represents a UPS API error
type TrackingError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ValidateTrackingNumber validates the character set and length accepted by
// the UPS Track API, preventing malformed path segments from reaching UPS.
func ValidateTrackingNumber(number string) error {
	if number != strings.TrimSpace(number) {
		return fmt.Errorf("invalid tracking number: leading or trailing whitespace is not allowed")
	}
	if len(number) < 7 || len(number) > 34 {
		return fmt.Errorf("invalid tracking number %q: expected 7 to 34 letters or digits", number)
	}
	for _, r := range number {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			continue
		}
		return fmt.Errorf("invalid tracking number %q: only letters and digits are allowed", number)
	}
	return nil
}

type upsTrackingEnvelope struct {
	TrackResponse struct {
		Shipment []upsTrackingShipment `json:"shipment"`
	} `json:"trackResponse"`
	Response struct {
		Errors []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	} `json:"response"`
}

type upsTrackingShipment struct {
	InquiryNumber string               `json:"inquiryNumber"`
	Package       []upsTrackingPackage `json:"package"`
}

type upsTrackingPackage struct {
	TrackingNumber string                `json:"trackingNumber"`
	PickupDate     string                `json:"pickupDate"`
	Activity       []upsTrackingActivity `json:"activity"`
	CurrentStatus  *upsTrackingStatus    `json:"currentStatus"`
	Service        *upsTrackingService   `json:"service"`
	DeliveryDate   []struct {
		Type string `json:"type"`
		Date string `json:"date"`
	} `json:"deliveryDate"`
}

type upsTrackingActivity struct {
	Date     string             `json:"date"`
	Time     string             `json:"time"`
	Status   *upsTrackingStatus `json:"status"`
	Location *struct {
		Address *struct {
			City        string `json:"city"`
			State       string `json:"stateProvince"`
			Country     string `json:"countryCode"`
			CountryName string `json:"country"`
		} `json:"address"`
	} `json:"location"`
}

type upsTrackingStatus struct {
	Code                      string `json:"code"`
	Description               string `json:"description"`
	SimplifiedTextDescription string `json:"simplifiedTextDescription"`
	StatusCode                string `json:"statusCode"`
	Type                      string `json:"type"`
}

type upsTrackingService struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

func decodeTrackingResponse(body []byte, requestedNumber string) (*TrackingResponse, error) {
	var envelope upsTrackingEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	if len(envelope.Response.Errors) > 0 {
		first := envelope.Response.Errors[0]
		return nil, &UPSError{StatusCode: http.StatusOK, Code: first.Code, Message: first.Message}
	}
	if len(envelope.TrackResponse.Shipment) == 0 {
		return nil, fmt.Errorf("UPS tracking response contained no shipment for %s", requestedNumber)
	}

	shipment := envelope.TrackResponse.Shipment[0]
	result := &TrackingResponse{TrackingNumber: shipment.InquiryNumber}
	if result.TrackingNumber == "" {
		result.TrackingNumber = requestedNumber
	}
	for _, pkg := range shipment.Package {
		tracked := mapUPSpackage(pkg)
		result.Packages = append(result.Packages, tracked)
		if len(result.Packages) == 1 {
			if tracked.TrackingNumber != "" {
				result.TrackingNumber = tracked.TrackingNumber
			}
			result.StatusCode = tracked.StatusCode
			result.StatusDesc = tracked.StatusDesc
			result.Service = tracked.Service
			result.ServiceDesc = tracked.ServiceDesc
			result.PickupDate = tracked.PickupDate
			result.ScheduledDate = tracked.ScheduledDate
			result.ActualDate = tracked.ActualDate
			result.CurrentStatus = tracked.CurrentStatus
			result.ShipmentEvents = tracked.ShipmentEvents
		}
		result.ExceptionEvents = append(result.ExceptionEvents, tracked.ExceptionEvents...)
	}
	result.PackageCount = len(result.Packages)
	return result, nil
}

func mapUPSpackage(pkg upsTrackingPackage) TrackedPackage {
	tracked := TrackedPackage{TrackingNumber: pkg.TrackingNumber, PickupDate: formatUPSDate(pkg.PickupDate)}
	if pkg.CurrentStatus != nil {
		tracked.StatusCode = pkg.CurrentStatus.StatusCode
		if tracked.StatusCode == "" {
			tracked.StatusCode = pkg.CurrentStatus.Code
		}
		tracked.StatusDesc = pkg.CurrentStatus.SimplifiedTextDescription
		if tracked.StatusDesc == "" {
			tracked.StatusDesc = pkg.CurrentStatus.Description
		}
		tracked.CurrentStatus = &TrackingStatus{Code: pkg.CurrentStatus.Code, Description: tracked.StatusDesc}
	}
	if pkg.Service != nil {
		tracked.Service = pkg.Service.Code
		tracked.ServiceDesc = pkg.Service.Description
	}
	for _, delivery := range pkg.DeliveryDate {
		switch strings.ToUpper(delivery.Type) {
		case "DEL":
			tracked.ActualDate = formatUPSDate(delivery.Date)
		case "EDD", "SCD", "ST":
			if tracked.ScheduledDate == "" {
				tracked.ScheduledDate = formatUPSDate(delivery.Date)
			}
		}
	}
	for _, activity := range pkg.Activity {
		event := ShipmentEvent{Timestamp: formatUPSActivityTime(activity.Date, activity.Time)}
		if activity.Status != nil {
			event.Type = activity.Status.Type
			event.Code = activity.Status.Code
			event.Description = strings.TrimSpace(activity.Status.Description)
			if event.Description == "" {
				event.Description = activity.Status.SimplifiedTextDescription
			}
		}
		if activity.Location != nil && activity.Location.Address != nil {
			address := activity.Location.Address
			event.City, event.State = address.City, address.State
			event.Country = address.Country
			if event.Country == "" {
				event.Country = address.CountryName
			}
			parts := make([]string, 0, 3)
			for _, part := range []string{address.City, address.State, address.Country} {
				if part = strings.TrimSpace(part); part != "" {
					parts = append(parts, part)
				}
			}
			event.Location = strings.Join(parts, ", ")
		}
		tracked.ShipmentEvents = append(tracked.ShipmentEvents, event)
		if strings.EqualFold(event.Type, "X") {
			tracked.ExceptionEvents = append(tracked.ExceptionEvents, event)
		}
	}
	return tracked
}

func formatUPSDate(value string) string {
	if len(value) == 8 {
		if parsed, err := time.Parse("20060102", value); err == nil {
			return parsed.Format("2006-01-02")
		}
	}
	return value
}

func formatUPSActivityTime(date, clock string) string {
	if len(date) == 8 && len(clock) >= 6 {
		if parsed, err := time.Parse("20060102150405", date+clock[:6]); err == nil {
			return parsed.Format("2006-01-02T15:04:05")
		}
	}
	if len(date) == 8 {
		return formatUPSDate(date)
	}
	return strings.TrimSpace(date + " " + clock)
}

// Track tracks a UPS shipment by tracking number
func (c *Client) Track(ctx context.Context, trackingNumber string, locale string) (*TrackingResponse, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("UPS API client is not initialized")
	}
	if err := ValidateTrackingNumber(trackingNumber); err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("/track/v1/details/%s", trackingNumber)

	// Add locale query parameter
	if locale == "" {
		locale = "en_US"
	}
	endpoint = endpoint + "?locale=" + url.QueryEscape(locale)

	resp, err := c.doRequest(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode() != http.StatusOK {
		return nil, ParseUPSError(resp)
	}

	result, err := decodeTrackingResponse(resp.Body(), trackingNumber)
	if err != nil {
		var upsErr *UPSError
		if errors.As(err, &upsErr) {
			return nil, upsErr
		}
		return nil, fmt.Errorf("failed to decode tracking response: %w", err)
	}
	return result, nil
}

// TrackRaw returns the raw tracking response body (for debugging)
func (c *Client) TrackRaw(ctx context.Context, trackingNumber string, locale string) ([]byte, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("UPS API client is not initialized")
	}
	if err := ValidateTrackingNumber(trackingNumber); err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("/track/v1/details/%s", trackingNumber)

	// Add locale query parameter
	if locale == "" {
		locale = "en_US"
	}
	endpoint = endpoint + "?locale=" + url.QueryEscape(locale)

	resp, err := c.doRequest(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode() != http.StatusOK {
		return nil, ParseUPSError(resp)
	}

	return resp.Body(), nil
}

// Legacy example methods (kept for compatibility)

// Item represents a generic API resource
type Item struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Metadata    Metadata  `json:"metadata,omitempty"`
}

// Metadata contains additional resource information
type Metadata struct {
	Tags       []string          `json:"tags,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// ListResponse represents a paginated list response
type ListResponse struct {
	Items      []Item `json:"items"`
	Total      int    `json:"total"`
	Limit      int    `json:"limit"`
	Offset     int    `json:"offset"`
	HasMore    bool   `json:"has_more"`
	NextOffset int    `json:"next_offset,omitempty"`
}

// List retrieves a paginated list of items
func (c *Client) List(ctx context.Context, limit, offset int) (*ListResponse, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("API client is not initialized; configure --api-url or a config file")
	}
	resp, err := c.client.R().
		SetContext(ctx).
		SetQueryParam("limit", fmt.Sprintf("%d", limit)).
		SetQueryParam("offset", fmt.Sprintf("%d", offset)).
		Get("/api/v1/items")

	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}

	if resp.StatusCode() != http.StatusOK {
		return nil, c.handleError(resp)
	}

	var result ListResponse
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &result, nil
}

// Get retrieves a single item by ID
func (c *Client) Get(ctx context.Context, id string) (*Item, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("API client is not initialized; configure --api-url or a config file")
	}
	resp, err := c.client.R().
		SetContext(ctx).
		SetPathParam("id", id).
		Get("/api/v1/items/{id}")

	if err != nil {
		return nil, fmt.Errorf("failed to get item: %w", err)
	}

	if resp.StatusCode() == http.StatusNotFound {
		return nil, &NotFoundError{Resource: id}
	}

	if resp.StatusCode() != http.StatusOK {
		return nil, c.handleError(resp)
	}

	var result Item
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &result, nil
}

// Search searches for items matching the query
func (c *Client) Search(ctx context.Context, query string, limit int) (*ListResponse, error) {
	if c == nil || c.client == nil {
		return nil, fmt.Errorf("API client is not initialized; configure --api-url or a config file")
	}
	resp, err := c.client.R().
		SetContext(ctx).
		SetQueryParam("q", query).
		SetQueryParam("limit", fmt.Sprintf("%d", limit)).
		Get("/api/v1/search")

	if err != nil {
		return nil, fmt.Errorf("failed to search items: %w", err)
	}

	if resp.StatusCode() != http.StatusOK {
		return nil, c.handleError(resp)
	}

	var result ListResponse
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &result, nil
}

// handleError processes error responses
func (c *Client) handleError(resp *resty.Response) error {
	return &APIError{
		StatusCode: resp.StatusCode(),
		Message:    resp.String(),
	}
}

// APIError represents an API error response
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("API error %d: %s", e.StatusCode, e.Message)
}

// NotFoundError represents a resource not found error
type NotFoundError struct {
	Resource string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("resource not found: %s", e.Resource)
}

// ValidationError represents a validation error
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Errorf("validation error for %s: %s", e.Field, e.Message).Error()
}
