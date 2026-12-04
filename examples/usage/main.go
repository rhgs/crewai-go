// Offline demo of token usage accounting: a two-task crew on mock LLMs that
// report a fixed usage per call, printed per task, per agent and for the
// whole Kickoff. With a real provider (llm/openai, llm/anthropic,
// llm/ollama, ...) the numbers come from the API instead.
package main

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

func main() {
	researchLLM := &mock.LLM{
		Responses: []string{"Go 1.26 is the minimum; crewai-go has zero dependencies."},
		Usage:     crewai.Usage{InputTokens: 1200, OutputTokens: 150, CacheReadTokens: 800},
	}
	writerLLM := &mock.LLM{
		Responses: []string{"crewai-go: a dependency-free CrewAI port for Go 1.26+."},
		Usage:     crewai.Usage{InputTokens: 400, OutputTokens: 60},
	}

	researcher := crewai.NewAgent("Researcher", "find facts", "precise", researchLLM)
	writer := crewai.NewAgent("Writer", "write one line", "concise", writerLLM)

	research := crewai.NewTask("Research crewai-go", "two facts", researcher)
	research.Name = "research"
	summary := crewai.NewTask("Summarize the facts", "one line", writer).WithContext(research)
	summary.Name = "summary"

	crew := crewai.NewCrew([]*crewai.Agent{researcher, writer}, []*crewai.Task{research, summary})

	// Optional app-level collector: also sees usage of failed kickoffs and
	// can span several kickoffs.
	app := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), app)

	out, err := crew.Kickoff(ctx, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "kickoff:", err)
		os.Exit(1)
	}

	fmt.Println("Final:", out.Final)
	fmt.Println()
	for _, t := range out.TasksOutput {
		fmt.Printf("task %-8s in=%5d out=%4d cached=%4d\n", t.Task, t.Usage.InputTokens, t.Usage.OutputTokens, t.Usage.CacheReadTokens)
	}
	roles := make([]string, 0, len(out.UsageByAgent))
	for role := range out.UsageByAgent {
		roles = append(roles, role)
	}
	sort.Strings(roles)
	for _, role := range roles {
		u := out.UsageByAgent[role]
		fmt.Printf("agent %-10s total=%5d requests=%d\n", role, u.TotalTokens(), u.Requests)
	}
	fmt.Printf("crew  total=%d (in %d, out %d) requests=%d\n",
		out.Usage.TotalTokens(), out.Usage.InputTokens, out.Usage.OutputTokens, out.Usage.Requests)
	fmt.Printf("app collector total=%d\n", app.Total().TotalTokens())
}
