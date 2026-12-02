package llm

import (
	"errors"
	"fmt"
	"net/http"
)

// APIError is a non-success response from OpenRouter.
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("openrouter: %s (status %d)", e.Message, e.StatusCode)
	}
	return fmt.Sprintf("openrouter: status %d", e.StatusCode)
}

// IsKeyError reports whether a failure means the server's OpenRouter key cannot
// be used. Rate limits and server errors are not key errors.
func IsKeyError(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden:
		return true
	default:
		return false
	}
}
