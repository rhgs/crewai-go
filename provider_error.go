package crewai

import (
	"fmt"
	"time"
)

// ProviderError is a failed request to an LLM provider (D-L12). The
// clients in llm/* return it, wrapped or not, for failures to send the
// request, read or decode the response, HTTP error statuses and API error
// bodies; find it with errors.As:
//
//	var pe *crewai.ProviderError
//	if errors.As(err, &pe) && pe.StatusCode == http.StatusTooManyRequests {
//		wait(pe.RetryAfter)
//	}
//
// Error() returns the same text the clients returned before v1.6.0, so
// logs and string checks do not change. Errors that are not about the
// request (missing credentials, encoding the request) are not
// ProviderErrors.
type ProviderError struct {
	// Provider names the client: "openai", "anthropic", "ollama", "xai",
	// "orcarouter".
	Provider string
	// Model is the client's model.
	Model string
	// StatusCode is the HTTP status; 0 when no response arrived (network
	// errors, timeouts) or for an error event inside a stream that had
	// started with 200 OK.
	StatusCode int
	// Code is the provider's error type when the body has one, such as
	// "rate_limit_error", "overloaded_error" or "insufficient_quota".
	Code string
	// Message is the provider's error message when the body has one.
	Message string
	// RetryAfter is the delay the provider asked for in a Retry-After
	// header (seconds or an HTTP date), capped at 24 hours; 0 when absent.
	// It is reported, never waited on.
	RetryAfter time.Duration
	// Err is the client's error with its usual text. It wraps the
	// underlying network or decoding error when there is one, so errors.Is
	// still finds context.Canceled or context.DeadlineExceeded.
	Err error
}

// Error implements error.
func (e *ProviderError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	if e.Message != "" {
		return fmt.Sprintf("%s: API error: %s", e.Provider, e.Message)
	}
	return fmt.Sprintf("%s: unexpected status %d", e.Provider, e.StatusCode)
}

// Unwrap returns Err.
func (e *ProviderError) Unwrap() error { return e.Err }
