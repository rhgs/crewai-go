package openai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/openai"
)

func bodyServer(t *testing.T, response string, check func(*http.Request, map[string]any)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if check != nil {
			check(r, body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWithHeaderCall(t *testing.T) {
	srv := bodyServer(t, `{"choices":[{"message":{"content":"ok"}}]}`, func(r *http.Request, _ map[string]any) {
		if got := r.Header.Get("X-Title"); got != "crewai-go" {
			t.Errorf("X-Title = %q", got)
		}
	})
	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithHeader("X-Title", "crewai-go"),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestWithHeaderAuthorizationIgnored(t *testing.T) {
	srv := bodyServer(t, `{"choices":[{"message":{"content":"ok"}}]}`, func(r *http.Request, _ map[string]any) {
		if got := r.Header.Get("Authorization"); got != "Bearer real-key" {
			t.Errorf("Authorization = %q", got)
		}
	})
	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("real-key"),
		openai.WithBaseURL(srv.URL),
		openai.WithHeader("Authorization", "Bearer evil"),
		openai.WithHeader("Content-Type", "text/plain"),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestWithHeadersMerge(t *testing.T) {
	srv := bodyServer(t, `{"choices":[{"message":{"content":"ok"}}]}`, func(r *http.Request, _ map[string]any) {
		if got := r.Header.Get("X-A"); got != "2" {
			t.Errorf("X-A = %q", got)
		}
		if got := r.Header.Get("X-B"); got != "b" {
			t.Errorf("X-B = %q", got)
		}
	})
	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithHeader("X-A", "1"),
		openai.WithHeaders(map[string]string{"X-A": "2", "X-B": "b"}),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestWithExtraBody(t *testing.T) {
	srv := bodyServer(t, `{"choices":[{"message":{"content":"ok"}}]}`, func(_ *http.Request, body map[string]any) {
		eb, ok := body["extra_body"].(map[string]any)
		if !ok {
			t.Fatalf("extra_body = %#v", body["extra_body"])
		}
		if eb["route"] != "fallback" {
			t.Errorf("route = %v", eb["route"])
		}
	})
	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithExtraBody(map[string]any{
			"extra_body": map[string]any{
				"models": []string{"a", "b"},
				"route":  "fallback",
			},
		}),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestWithExtraBodyReservedKeys(t *testing.T) {
	srv := bodyServer(t, `{"choices":[{"message":{"content":"ok"}}]}`, func(_ *http.Request, body map[string]any) {
		if body["model"] != "gpt-4o-mini" {
			t.Errorf("model = %v", body["model"])
		}
		if body["temperature"] != 0.7 {
			t.Errorf("temperature = %v", body["temperature"])
		}
		if body["custom"] != "ok" {
			t.Errorf("custom = %v", body["custom"])
		}
	})
	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithExtraBody(map[string]any{
			"model":       "hacked",
			"messages":    []any{},
			"temperature": 9.0,
			"custom":      "ok",
		}),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestWithExtraBodyFastPath(t *testing.T) {
	srv := bodyServer(t, `{"choices":[{"message":{"content":"ok"}}]}`, func(_ *http.Request, body map[string]any) {
		if len(body) != 3 {
			t.Fatalf("body keys = %#v, want model/messages/temperature only", body)
		}
		for _, k := range []string{"model", "messages", "temperature"} {
			if _, ok := body[k]; !ok {
				t.Errorf("missing %q", k)
			}
		}
	})
	llm := openai.New("gpt-4o-mini", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestWithHeaderStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Title"); got != "crewai-go" {
			t.Errorf("X-Title = %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithHeader("X-Title", "crewai-go"),
	)
	if _, err := crewai.CollectStream(context.Background(), llm.CallStream(context.Background(), []crewai.Message{crewai.UserMessage("hi")})); err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestWithHeaderWebSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Title"); got != "crewai-go" {
			t.Errorf("X-Title = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"answer","annotations":[{"type":"url_citation","url_citation":{"url":"https://example.com","title":"Example"}}]}}]}`)
	}))
	defer srv.Close()

	llm := openai.New("gpt-5-search-api",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithHeader("X-Title", "crewai-go"),
	)
	hits, err := llm.WebSearch(context.Background(), "go", 1)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %#v", hits)
	}
}

// Keys differing only in case are one header; the later option wins, every run.
func TestWithHeaderCaseInsensitiveLastWins(t *testing.T) {
	for i := 0; i < 50; i++ {
		srv := bodyServer(t, `{"choices":[{"message":{"content":"ok"}}]}`, func(r *http.Request, _ map[string]any) {
			if got := r.Header.Values("X-Foo"); len(got) != 1 || got[0] != "2" {
				t.Errorf("X-Foo = %q, want [2]", got)
			}
		})
		llm := openai.New("gpt-4o-mini",
			openai.WithAPIKey("k"),
			openai.WithBaseURL(srv.URL),
			openai.WithHeader("X-Foo", "1"),
			openai.WithHeaders(map[string]string{"x-foo": "2"}),
		)
		if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
			t.Fatalf("error: %v", err)
		}
	}
}

// A static Accept must not break SSE streaming.
func TestWithHeaderAcceptCannotOverrideStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Accept = %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithHeader("Accept", "application/json"),
	)
	if _, err := crewai.CollectStream(context.Background(), llm.CallStream(context.Background(), []crewai.Message{crewai.UserMessage("hi")})); err != nil {
		t.Fatalf("error: %v", err)
	}
}

// Merging extras re-encodes the typed payload; numbers in it (e.g. a tool
// schema bound) must survive exactly, not be rounded through float64.
func TestWithExtraBodyPreservesLargeIntegers(t *testing.T) {
	var raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()

	llm := openai.New("gpt-4o-mini",
		openai.WithAPIKey("k"),
		openai.WithBaseURL(srv.URL),
		openai.WithExtraBody(map[string]any{"custom": "x"}),
	)
	tools := []crewai.ToolSpec{{
		Type: "function",
		Function: crewai.ToolFunction{
			Name:        "pick",
			Description: "pick a number",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer","maximum":9007199254740993}}}`),
		},
	}}
	if _, err := llm.CallWithTools(context.Background(), []crewai.Message{crewai.UserMessage("hi")}, tools); err != nil {
		t.Fatalf("error: %v", err)
	}
	if !strings.Contains(raw, `"maximum":9007199254740993`) {
		t.Errorf("body = %s, want exact maximum 9007199254740993", raw)
	}
}
