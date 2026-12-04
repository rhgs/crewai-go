package openai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/openai"
)

func sseServer(t *testing.T, body string, gotReq *map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if gotReq != nil {
			_ = json.Unmarshal(raw, gotReq)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// drain reads the stream and fails if Done arrives before usage was reported.
func drain(t *testing.T, ctx context.Context, c *crewai.UsageCollector, ch <-chan crewai.StreamChunk, wantBeforeDone crewai.Usage) {
	t.Helper()
	for chunk := range ch {
		if chunk.Err != nil {
			t.Fatalf("stream error: %v", chunk.Err)
		}
		if chunk.Done && c.Total() != wantBeforeDone {
			t.Fatalf("at Done usage = %+v, want %+v", c.Total(), wantBeforeDone)
		}
	}
	_ = ctx
}

const sseWithUsage = "data: {\"choices\":[{\"delta\":{\"content\":\"he\"}}]}\n\n" +
	"data: {\"choices\":[{\"delta\":{\"content\":\"llo\"},\"finish_reason\":\"stop\"}]}\n\n" +
	"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":30,\"completion_tokens\":2,\"prompt_tokens_details\":{\"cached_tokens\":16}}}\n\n" +
	"data: [DONE]\n\n"

func TestStreamUsage_IncludeUsageAndReportBeforeDone(t *testing.T) {
	var req map[string]any
	srv := sseServer(t, sseWithUsage, &req)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	want := crewai.Usage{InputTokens: 30, OutputTokens: 2, CacheReadTokens: 16, Requests: 1}
	drain(t, ctx, c, llm.CallStream(ctx, []crewai.Message{crewai.UserMessage("hi")}), want)
	if c.Total() != want {
		t.Fatalf("usage = %+v, want %+v", c.Total(), want)
	}
	opts, _ := req["stream_options"].(map[string]any)
	if opts["include_usage"] != true {
		t.Fatalf("stream_options = %v, want include_usage true", req["stream_options"])
	}
}

func TestStreamUsage_OptOut(t *testing.T) {
	var req map[string]any
	srv := sseServer(t, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n", &req)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL), openai.WithStreamUsage(false))
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	drain(t, ctx, c, llm.CallStream(ctx, []crewai.Message{crewai.UserMessage("hi")}), crewai.Usage{})
	if _, ok := req["stream_options"]; ok {
		t.Fatalf("stream_options sent with WithStreamUsage(false): %v", req["stream_options"])
	}
	if !c.Total().IsZero() {
		t.Fatalf("usage = %+v, want zero", c.Total())
	}
}

// EOF without [DONE] (some gateways) still reports the usage chunk once.
func TestStreamUsage_EOFWithoutDoneReportsOnce(t *testing.T) {
	body := "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":1}}\n\n"
	srv := sseServer(t, body, nil)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	want := crewai.Usage{InputTokens: 4, OutputTokens: 1, Requests: 1}
	drain(t, ctx, c, llm.CallStream(ctx, []crewai.Message{crewai.UserMessage("hi")}), want)
	if c.Total() != want {
		t.Fatalf("usage = %+v, want %+v (once)", c.Total(), want)
	}
}

// A stream that errors after the usage chunk still reports it (billed).
func TestStreamUsage_ErrorAfterUsageStillReported(t *testing.T) {
	body := "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":8,\"completion_tokens\":3}}\n\n" +
		"data: {\"error\":{\"message\":\"boom\"}}\n\n"
	srv := sseServer(t, body, nil)
	llm := openai.New("gpt-4o", openai.WithAPIKey("k"), openai.WithBaseURL(srv.URL))
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	var gotErr bool
	for chunk := range llm.CallStream(ctx, []crewai.Message{crewai.UserMessage("hi")}) {
		if chunk.Err != nil {
			gotErr = true
		}
	}
	if !gotErr {
		t.Fatal("want stream error")
	}
	if c.Total() != (crewai.Usage{InputTokens: 8, OutputTokens: 3, Requests: 1}) {
		t.Fatalf("usage = %+v", c.Total())
	}
}
