package websearch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

const maxResponseSize = 1 << 20 // 1 MB

// searchRequestError exposes a fixed diagnostic and retains the cause for
// connectivity classification without serializing it to logs or clients.
type searchRequestError struct {
	provider string
	category string
	cause    error
}

func (e *searchRequestError) Error() string { return e.provider + ": " + e.category }
func (e *searchRequestError) Unwrap() error { return e.cause }

func searchRequestFailure(provider, category string, cause error) error {
	switch {
	case errors.Is(cause, context.Canceled):
		category = "request canceled"
	case errors.Is(cause, context.DeadlineExceeded):
		category = "request timed out"
	}
	return &searchRequestError{provider: provider, category: category, cause: cause}
}

func searchStatusFailure(provider string, status int) error {
	category := "upstream rejected request"
	switch status {
	case http.StatusUnauthorized:
		category = "authentication rejected"
	case http.StatusForbidden:
		category = "access denied"
	case http.StatusPaymentRequired:
		category = "credits exhausted"
	case http.StatusTooManyRequests:
		category = "rate limited"
	case http.StatusProxyAuthRequired:
		category = "proxy authentication rejected"
	}
	return fmt.Errorf("%s: status %d: %s", provider, status, category)
}
