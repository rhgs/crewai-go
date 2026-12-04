package anthropic_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/anthropic"
)

func anthServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func collectUsage(fn func(ctx context.Context)) crewai.Usage {
	c := &crewai.UsageCollector{}
	fn(crewai.ContextWithUsage(context.Background(), c))
	return c.Total()
}

// Anthropic's input_tokens excludes cache reads and writes; crewai.Usage
// folds cache reads into InputTokens and keeps cache writes separate.
func TestUsage_CallWithCache(t *testing.T) {
	srv := anthServer(t, `{"content":[{"type":"text","text":"ok"}],
		"usage":{"input_tokens":20,"output_tokens":7,"cache_creation_input_tokens":300,"cache_read_input_tokens":1000}}`)
	llm := anthropic.New("claude", anthropic.WithAPIKey("k"), anthropic.WithBaseURL(srv.URL))
	got := collectUsage(func(ctx context.Context) {
		if _, err := llm.Call(ctx, []crewai.Message{crewai.UserMessage("hi")}); err != nil {
			t.Fatal(err)
		}
	})
	want := crewai.Usage{InputTokens: 1020, OutputTokens: 7, CacheReadTokens: 1000, CacheWriteTokens: 300, Requests: 1}
	if got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
	if got.TotalTokens() != 1027 {
		t.Fatalf("TotalTokens = %d", got.TotalTokens())
	}
}

func TestUsage_MissingUsage(t *testing.T) {
	srv := anthServer(t, `{"content":[{"type":"text","text":"ok"}]}`)
	llm := anthropic.New("claude", anthropic.WithAPIKey("k"), anthropic.WithBaseURL(srv.URL))
	got := collectUsage(func(ctx context.Context) {
		if _, err := llm.Call(ctx, []crewai.Message{crewai.UserMessage("hi")}); err != nil {
			t.Fatal(err)
		}
	})
	if !got.IsZero() {
		t.Fatalf("usage = %+v, want zero", got)
	}
}

func TestUsage_CallWithToolsAndWebSearch(t *testing.T) {
	srv := anthServer(t, `{"content":[{"type":"text","text":"done"}],"usage":{"input_tokens":11,"output_tokens":3}}`)
	llm := anthropic.New("claude", anthropic.WithAPIKey("k"), anthropic.WithBaseURL(srv.URL))
	got := collectUsage(func(ctx context.Context) {
		if _, err := llm.CallWithTools(ctx, []crewai.Message{crewai.UserMessage("hi")}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := llm.WebSearch(ctx, "go", 3); err != nil {
			t.Fatal(err)
		}
	})
	want := crewai.Usage{InputTokens: 22, OutputTokens: 6, Requests: 2}
	if got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
}
