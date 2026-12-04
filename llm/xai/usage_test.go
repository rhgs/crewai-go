package xai_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/xai"
)

func TestUsage_DelegatesToOpenAI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":6,"completion_tokens":2}}`)
	}))
	defer srv.Close()
	llm := xai.New("grok", xai.WithAPIKey("k"), xai.WithBaseURL(srv.URL))
	c := &crewai.UsageCollector{}
	if _, err := llm.Call(crewai.ContextWithUsage(context.Background(), c), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatal(err)
	}
	if want := (crewai.Usage{InputTokens: 6, OutputTokens: 2, Requests: 1}); c.Total() != want {
		t.Fatalf("usage = %+v, want %+v", c.Total(), want)
	}
}
