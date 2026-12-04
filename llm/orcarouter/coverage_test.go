package orcarouter_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/orcarouter"
)

func TestTemperature(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL(srv.URL),
		orcarouter.WithTemperature(0.2),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	if got, _ := rec.body["temperature"].(float64); got != 0.2 {
		t.Errorf("temperature = %v", rec.body["temperature"])
	}
}

func TestSessionIDOverridesHeader(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL(srv.URL),
		orcarouter.WithHeaders(map[string]string{"X-OrcaRouter-Session-Id": "old"}),
		orcarouter.WithSessionID("new"),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	if got := rec.header.Get("X-OrcaRouter-Session-Id"); got != "new" {
		t.Errorf("session header = %q", got)
	}
}

// Any casing of the session header passed via WithHeaders loses to
// WithSessionID, on every run (no map-order dependence).
func TestSessionIDOverridesHeaderAnyCase(t *testing.T) {
	for i := 0; i < 50; i++ {
		srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
		llm := orcarouter.New("orcarouter/auto",
			orcarouter.WithAPIKey("k"),
			orcarouter.WithBaseURL(srv.URL),
			orcarouter.WithHeaders(map[string]string{"x-orcarouter-session-id": "old"}),
			orcarouter.WithSessionID("new"),
		)
		if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
			t.Fatalf("error: %v", err)
		}
		if got := rec.header.Values("X-OrcaRouter-Session-Id"); len(got) != 1 || got[0] != "new" {
			t.Fatalf("run %d: session header = %q, want [new]", i, got)
		}
	}
}

func TestFallbackModelsFilterAndCap(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL(srv.URL),
		orcarouter.WithFallbackModels("a", " ", "", "b", "c", "d", "e", "f"),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	eb, ok := rec.body["extra_body"].(map[string]any)
	if !ok {
		t.Fatalf("extra_body missing: %#v", rec.body["extra_body"])
	}
	models, _ := eb["models"].([]any)
	if len(models) != 5 {
		t.Fatalf("len(models) = %d, want 5", len(models))
	}
	for i, want := range []string{"a", "b", "c", "d", "e"} {
		if models[i] != want {
			t.Errorf("models[%d] = %v, want %q", i, models[i], want)
		}
	}
}

func TestNoFallbackWithoutModels(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL(srv.URL),
		orcarouter.WithFallbackModels(" ", ""),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	if _, ok := rec.body["extra_body"]; ok {
		t.Errorf("extra_body should be absent: %#v", rec.body["extra_body"])
	}
}

type countingTransport struct{ calls int }

func (t *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	t.calls++
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"ok"}}]}`)),
	}, nil
}

func TestHTTPClient(t *testing.T) {
	tr := &countingTransport{}
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL("http://example.invalid"),
		orcarouter.WithHTTPClient(&http.Client{Transport: tr}),
	)
	out, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if out != "ok" || tr.calls != 1 {
		t.Errorf("out = %q, calls = %d", out, tr.calls)
	}
}

func TestUnexpectedStatus(t *testing.T) {
	srv, _ := recordServer(t, http.StatusInternalServerError, `{"choices":[]}`)
	llm := orcarouter.New("orcarouter/auto", orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))
	_, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")})
	if err == nil || !strings.Contains(err.Error(), "unexpected status 500") {
		t.Fatalf("err = %v", err)
	}
}

func TestAPIErrorObject(t *testing.T) {
	srv, _ := recordServer(t, http.StatusOK, `{"error":{"message":"boom"}}`)
	llm := orcarouter.New("orcarouter/auto", orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))
	_, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestMissingKeyOnToolCalling(t *testing.T) {
	t.Setenv("ORCAROUTER_API_KEY", "")
	llm := orcarouter.New("orcarouter/auto")
	if _, err := llm.CallWithTools(context.Background(), nil, nil); err == nil {
		t.Fatal("CallWithTools: expected error")
	}
	if _, err := llm.WebSearch(context.Background(), "go", 1); err == nil {
		t.Fatal("WebSearch: expected error")
	}
}

func TestMissingKeyOnStream(t *testing.T) {
	t.Setenv("ORCAROUTER_API_KEY", "")
	llm := orcarouter.New("orcarouter/auto")
	ch := llm.CallStream(context.Background(), nil)
	if ch == nil {
		t.Fatal("CallStream returned nil channel")
	}
	chunk, ok := <-ch
	if !ok || chunk.Err == nil || !strings.Contains(chunk.Err.Error(), "ORCAROUTER_API_KEY") {
		t.Fatalf("chunk = %#v, ok = %v", chunk, ok)
	}
	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after the error chunk")
	}
}
