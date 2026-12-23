// Package providererr builds crewai.ProviderError values for the clients
// in llm/*.
package providererr

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rhgs/crewai-go"
)

// maxRetryAfter caps the reported Retry-After delay.
const maxRetryAfter = 24 * time.Hour

// Wrap returns err as a *crewai.ProviderError. resp may be nil (no
// response arrived); when set, its status and Retry-After are recorded.
func Wrap(provider, model string, resp *http.Response, err error) error {
	return API(provider, model, resp, "", "", err)
}

// API is Wrap for an error body: code and message are the provider's error
// type and message.
func API(provider, model string, resp *http.Response, code, message string, err error) error {
	pe := &crewai.ProviderError{
		Provider: provider,
		Model:    model,
		Code:     code,
		Message:  message,
		Err:      err,
	}
	if resp != nil {
		pe.StatusCode = resp.StatusCode
		pe.RetryAfter = RetryAfter(resp.Header.Get("Retry-After"), time.Now())
	}
	return pe
}

// RetryAfter parses a Retry-After value: delay seconds or an HTTP date
// (RFC 9110 §10.2.3). Invalid, past and negative values give 0; values
// above 24 hours are capped.
func RetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		if secs > int64(maxRetryAfter/time.Second) {
			return maxRetryAfter
		}
		return time.Duration(secs) * time.Second
	}
	t, err := http.ParseTime(v)
	if err != nil {
		return 0
	}
	return min(max(t.Sub(now), 0), maxRetryAfter)
}
