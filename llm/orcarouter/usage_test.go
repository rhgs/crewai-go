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
