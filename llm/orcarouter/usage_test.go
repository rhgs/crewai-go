package orcarouter_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/orcarouter"
)

// End to end: a crew on OrcaRouter (delegating to llm/openai) gets the
// provider's usage on CrewOutput without any OrcaRouter-specific code.
func TestUsage_CrewOnOrcaRouter(t *testing.T) {
	srv, _ := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}],
		"usage":{"prompt_tokens":40,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":8}}}`)
	llm := orcarouter.NewAuto(orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))
	a := crewai.NewAgent("A", "", "", llm)
	out, err := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := crewai.Usage{InputTokens: 40, OutputTokens: 10, CacheReadTokens: 8, Requests: 1}
	if out.Usage != want || out.TasksOutput[0].Usage != want || out.UsageByAgent["A"] != want {
		t.Fatalf("usage = %+v / %+v / %+v", out.Usage, out.TasksOutput[0].Usage, out.UsageByAgent)
	}
}

func TestStreamUsage_OptOutPassThrough(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []orcarouter.Option
		want bool
	}{
		{"default on", nil, true},
		{"opt out", []orcarouter.Option{orcarouter.WithStreamUsage(false)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, rec := recordServer(t, http.StatusOK, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\ndata: [DONE]\n\n")
			opts := append([]orcarouter.Option{orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL)}, tc.opts...)
			llm := orcarouter.NewAuto(opts...)
			if _, err := crewai.CollectStream(context.Background(), llm.CallStream(context.Background(), []crewai.Message{crewai.UserMessage("hi")})); err != nil {
				t.Fatal(err)
			}
			_, sent := rec.body["stream_options"]
			if sent != tc.want {
				t.Fatalf("stream_options sent = %v, want %v (body %v)", sent, tc.want, rec.body)
			}
		})
	}
}

// End to end with streaming: a crew with WithStream gets the usage chunk of
// the SSE stream, counted once.
func TestStreamUsage_CrewWithStream(t *testing.T) {
	sse := "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":50,\"completion_tokens\":5}}\n\n" +
		"data: [DONE]\n\n"
	srv, _ := recordServer(t, http.StatusOK, sse)
	llm := orcarouter.NewAuto(orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))
	a := crewai.NewAgent("A", "", "", llm)
	crew := crewai.NewCrew([]*crewai.Agent{a}, []*crewai.Task{crewai.NewTask("t", "", a)}).
		WithStream(func(crewai.StreamChunk) {})
	out, err := crew.Kickoff(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (crewai.Usage{InputTokens: 50, OutputTokens: 5, Requests: 1}); out.Usage != want {
		t.Fatalf("usage = %+v, want %+v", out.Usage, want)
	}
}
