package providererr

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/rhgs/crewai-go"
)

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		in   string
		want time.Duration
	}{
		{"", 0},
		{"  ", 0},
		{"7", 7 * time.Second},
		{" 120 ", 2 * time.Minute},
		{"0", 0},
		{"-5", 0},
		{"999999999999999", 24 * time.Hour},
		{"abc", 0},
		{now.Add(90 * time.Second).Format(http.TimeFormat), 90 * time.Second},
		{now.Add(-time.Hour).Format(http.TimeFormat), 0},
		{now.Add(48 * time.Hour).Format(http.TimeFormat), 24 * time.Hour},
	} {
		if got := RetryAfter(tc.in, now); got != tc.want {
			t.Errorf("RetryAfter(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestWrapAndAPI(t *testing.T) {
	resp := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"3"}}}
	base := fmt.Errorf("openai: API error: %s", "slow down")
	err := API("openai", "m", resp, "rate_limit_error", "slow down", base)
	var pe *crewai.ProviderError
	if !errors.As(err, &pe) || pe.StatusCode != 429 || pe.RetryAfter != 3*time.Second || pe.Code != "rate_limit_error" ||
		pe.Message != "slow down" || pe.Model != "m" || pe.Provider != "openai" || err.Error() != base.Error() {
		t.Fatalf("%#v", pe)
	}
	netErr := fmt.Errorf("openai: sending request: %w", context.DeadlineExceeded)
	err = Wrap("openai", "m", nil, netErr)
	if !errors.As(err, &pe) || pe.StatusCode != 0 || pe.RetryAfter != 0 || !errors.Is(err, context.DeadlineExceeded) || err.Error() != netErr.Error() {
		t.Fatalf("%#v", pe)
	}
}
