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

func TestStreamUsage_MessageStartAndDelta(t *testing.T) {
	body := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":20,\"cache_creation_input_tokens\":5,\"cache_read_input_tokens\":100,\"output_tokens\":1}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":15}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	llm := anthropic.New("claude", anthropic.WithAPIKey("k"), anthropic.WithBaseURL(srv.URL))
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	want := crewai.Usage{InputTokens: 120, OutputTokens: 15, CacheReadTokens: 100, CacheWriteTokens: 5, Requests: 1}
	for chunk := range llm.CallStream(ctx, []crewai.Message{crewai.UserMessage("hi")}) {
		if chunk.Err != nil {
			t.Fatal(chunk.Err)
		}
		if chunk.Done && c.Total() != want {
			t.Fatalf("at Done usage = %+v, want %+v", c.Total(), want)
		}
	}
	if c.Total() != want {
		t.Fatalf("usage = %+v, want %+v", c.Total(), want)
	}
}

// Without message_stop (EOF after text) the received counts are reported once.
func TestStreamUsage_EOFWithoutStop(t *testing.T) {
	body := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":1}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"x\"}}\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	llm := anthropic.New("claude", anthropic.WithAPIKey("k"), anthropic.WithBaseURL(srv.URL))
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	for range llm.CallStream(ctx, []crewai.Message{crewai.UserMessage("hi")}) {
	}
	if want := (crewai.Usage{InputTokens: 7, OutputTokens: 1, Requests: 1}); c.Total() != want {
		t.Fatalf("usage = %+v, want %+v", c.Total(), want)
	}
}
