package crewai_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/rhgs/crewai-go"
)

func TestProviderError(t *testing.T) {
	inner := fmt.Errorf("anthropic: sending request: %w", context.Canceled)
	pe := &crewai.ProviderError{Provider: "anthropic", Err: inner}
	if pe.Error() != inner.Error() || !errors.Is(pe, context.Canceled) || pe.Unwrap() != inner {
		t.Fatalf("%v", pe)
	}
	if got := (&crewai.ProviderError{Provider: "p", Message: "m"}).Error(); got != "p: API error: m" {
		t.Fatal(got)
	}
	if got := (&crewai.ProviderError{Provider: "p", StatusCode: 503}).Error(); got != "p: unexpected status 503" {
		t.Fatal(got)
	}
	var target *crewai.ProviderError
	if !errors.As(fmt.Errorf("task: %w", pe), &target) || target != pe {
		t.Fatal("errors.As through a wrap")
	}
}
