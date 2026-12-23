package orcarouter_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/orcarouter"
)

func TestProviderError_Name(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "9")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := orcarouter.New("m", orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))
	msgs := []crewai.Message{crewai.UserMessage("hi")}
	_, err := c.Call(t.Context(), msgs)
	var streamErr error
	for ch := range c.CallStream(t.Context(), msgs) {
		if ch.Err != nil {
			streamErr = ch.Err
		}
	}
	for _, e := range []error{err, streamErr} {
		var pe *crewai.ProviderError
		if !errors.As(e, &pe) || pe.Provider != "orcarouter" || pe.StatusCode != 429 || pe.RetryAfter.Seconds() != 9 || !strings.HasPrefix(e.Error(), "openai: ") {
			t.Fatalf("%T %v %+v", e, e, pe)
		}
	}
}
