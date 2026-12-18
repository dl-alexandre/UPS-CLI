package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/dl-alexandre/cli-tools/retry"
	"github.com/go-resty/resty/v2"
)

// RequestBuilder is a function that builds a fresh request for each retry attempt
type RequestBuilder func() *resty.Request

// RetryConfig configures retry behavior
type RetryConfig struct {
	MaxRetries  int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	RetryStatus map[int]bool // Status codes to retry
}

// DefaultRetryConfig returns default retry configuration
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries: 3,
		BaseDelay:  1 * time.Second,
		MaxDelay:   30 * time.Second,
		RetryStatus: map[int]bool{
			http.StatusTooManyRequests:     true, // 429
			http.StatusInternalServerError: true, // 500
			http.StatusBadGateway:          true, // 502
			http.StatusServiceUnavailable:  true, // 503
			http.StatusGatewayTimeout:      true, // 504
		},
	}
}

// NoRetryConfig returns a config that never retries (for ship operations)
func NoRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries:  0,
		BaseDelay:   0,
		MaxDelay:    0,
		RetryStatus: map[int]bool{},
	}
}

// SafeRetryConfig returns config that only retries on 429 (for semi-idempotent operations)
func SafeRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries: 2,
		BaseDelay:  1 * time.Second,
		MaxDelay:   10 * time.Second,
		RetryStatus: map[int]bool{
			http.StatusTooManyRequests: true, // 429 only
		},
	}
}

// DoWithRetry executes a request with retry logic
// The builder is called fresh for each attempt to avoid body reuse issues
func DoWithRetry(ctx context.Context, buildRequest RequestBuilder, config RetryConfig) (*resty.Response, error) {
	// Preserve one transaction ID and rebuild the body for every attempt.
	// MaxAttempts includes the first call. In particular, zero retries for
	// shipment creation must translate to one attempt, never the library default.
	transID := generateTransactionID()
	attempts := 0
	result := retry.Do(ctx, retry.Config{
		MaxAttempts: 1 + max(config.MaxRetries, 0), InitialDelay: config.BaseDelay, MaxDelay: config.MaxDelay, Jitter: 0.25,
	}, func(ctx context.Context) retry.Result[*resty.Response] {
		attempts++
		req := buildRequest()
		if supplied := req.Header.Get("transId"); attempts == 1 && supplied != "" {
			transID = supplied
		}
		req.SetHeader("transId", transID)
		if req.Header.Get("transactionSrc") == "" {
			req.SetHeader("transactionSrc", "ups-cli")
		}
		resp, err := req.SetContext(ctx).Execute(req.Method, req.URL)
		if err != nil {
			return retry.Result[*resty.Response]{Err: err, Retry: ctx.Err() == nil}
		}
		delay, _ := retry.RetryAfter(resp.Header().Get("Retry-After"))
		return retry.Result[*resty.Response]{Value: resp, Retry: config.RetryStatus[resp.StatusCode()], RetryAfter: delay}
	})
	if result.Err != nil {
		return nil, fmt.Errorf("request failed after %d attempts: %w", attempts, result.Err)
	}
	return result.Value, nil
}

// generateTransactionID creates a unique transaction ID
func generateTransactionID() string {
	return fmt.Sprintf("upscli-%d", time.Now().UnixNano())
}
