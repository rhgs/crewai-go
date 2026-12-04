package openai_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/openai"
)

func usageServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func collect(t *testing.T, fn func(ctx context.Context)) crewai.Usage {
	t.Helper()
	c := &crewai.UsageCollector{}
	fn(crewai.ContextWithUsage(context.Background(), c))
	return c.Total()
}

func TestUsage_CallFullDetails(t *testing.T) {
	srv := usageServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}],
		"usage":{"prompt_tokens":120,"completion_tokens":30,"total_tokens":150,
		"prompt_tokens_details":{"cached_tokens":64},"completion_tokens_details":{"reasoning_tokens":12}}}`)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	got := collect(t, func(ctx context.Context) {
		if _, err := llm.Call(ctx, []crewai.Message{crewai.UserMessage("hi")}); err != nil {
			t.Fatal(err)
		}
	})
	want := crewai.Usage{InputTokens: 120, OutputTokens: 30, CacheReadTokens: 64, ReasoningTokens: 12, Requests: 1}
	if got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
}

func TestUsage_CallPartialAndMissing(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want crewai.Usage
	}{
		"no details": {`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`,
			crewai.Usage{InputTokens: 5, OutputTokens: 2, Requests: 1}},
		"null details": {`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":5,"completion_tokens":2,"prompt_tokens_details":null}}`,
			crewai.Usage{InputTokens: 5, OutputTokens: 2, Requests: 1}},
		"no usage":   {`{"choices":[{"message":{"content":"ok"}}]}`, crewai.Usage{}},
		"null usage": {`{"choices":[{"message":{"content":"ok"}}],"usage":null}`, crewai.Usage{}},
	} {
		t.Run(name, func(t *testing.T) {
			srv := usageServer(t, http.StatusOK, tc.body)
			llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
			got := collect(t, func(ctx context.Context) {
				if _, err := llm.Call(ctx, []crewai.Message{crewai.UserMessage("hi")}); err != nil {
					t.Fatal(err)
				}
			})
			if got != tc.want {
				t.Fatalf("usage = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// Tokens billed on a response the client then rejects are still counted.
func TestUsage_CallNoChoicesStillCounted(t *testing.T) {
	srv := usageServer(t, http.StatusOK, `{"choices":[],"usage":{"prompt_tokens":9,"completion_tokens":0}}`)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	got := collect(t, func(ctx context.Context) {
		if _, err := llm.Call(ctx, []crewai.Message{crewai.UserMessage("hi")}); err == nil {
			t.Fatal("want error for no choices")
		}
	})
	if got.InputTokens != 9 {
		t.Fatalf("usage = %+v", got)
	}
}

func TestUsage_ErrorStatusWithoutUsage(t *testing.T) {
	srv := usageServer(t, http.StatusInternalServerError, `{"error":{"message":"boom"}}`)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	got := collect(t, func(ctx context.Context) {
		_, _ = llm.Call(ctx, []crewai.Message{crewai.UserMessage("hi")})
	})
	if !got.IsZero() {
		t.Fatalf("usage = %+v, want zero", got)
	}
}

func TestUsage_CallWithToolsAndWebSearch(t *testing.T) {
	srv := usageServer(t, http.StatusOK, `{"choices":[{"message":{"content":"done","annotations":[]}}],
		"usage":{"prompt_tokens":10,"completion_tokens":4}}`)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	got := collect(t, func(ctx context.Context) {
		if _, err := llm.CallWithTools(ctx, []crewai.Message{crewai.UserMessage("hi")}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := llm.WebSearch(ctx, "go", 3); err != nil {
			t.Fatal(err)
		}
	})
	want := crewai.Usage{InputTokens: 20, OutputTokens: 8, Requests: 2}
	if got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
}
