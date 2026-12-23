package anthropic

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rhgs/crewai-go"
)

// peCase sends one request to a test server and checks the
// *crewai.ProviderError that comes back.
type peCase struct {
	name     string
	call     string // "call", "tools", "stream", "search"
	status   int
	header   map[string]string
	body     string
	wantText string // prefix of err.Error()
	want     crewai.ProviderError
}

func callKind(ctx context.Context, c *Client, kind string) error {
	msgs := []crewai.Message{crewai.UserMessage("hi")}
	switch kind {
	case "tools":
		_, err := c.CallWithTools(ctx, msgs, nil)
		return err
	case "stream":
		for ch := range c.CallStream(ctx, msgs) {
			if ch.Err != nil {
				return ch.Err
			}
		}
		return nil
	case "search":
		_, err := c.WebSearch(ctx, "q", 3)
		return err
	}
	_, err := c.Call(ctx, msgs)
	return err
}

func runPECases(t *testing.T, newClient func(url string) *Client, cases []peCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			err := callKind(t.Context(), newClient(srv.URL), tc.call)
			var pe *crewai.ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("not a ProviderError: %T %v", err, err)
			}
			if !strings.HasPrefix(err.Error(), tc.wantText) {
				t.Errorf("text %q, want prefix %q", err.Error(), tc.wantText)
			}
			got := *pe
			got.Err = nil
			if got != tc.want {
				t.Errorf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestProviderError_Dial(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	for _, kind := range []string{"call", "tools", "stream", "search"} {
		err := callKind(t.Context(), newPEClient(url), kind)
		var pe *crewai.ProviderError
		if !errors.As(err, &pe) || pe.StatusCode != 0 || !strings.Contains(err.Error(), "sending") {
			t.Errorf("%s: %T %v", kind, err, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	err := callKind(ctx, newPEClient(slow.URL), "call")
	var pe *crewai.ProviderError
	if !errors.As(err, &pe) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: %T %v", err, err)
	}
}
