// OrcaRouter example: an agent running on an OpenAI-compatible gateway with
// 200+ models behind one key.
//
// Run:
//
//	export ORCAROUTER_API_KEY=sk-orca-...
//	go run ./examples/orcarouter
//
// Optional:
//
//	ORCAROUTER_MODEL=anthropic/claude-opus-4.8 go run ./examples/orcarouter
//	ORCAROUTER_SESSION_ID=crew-42 go run ./examples/orcarouter
//
// The same settings are documented as a config file in config.example.json.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/orcarouter"
	"github.com/rhgs/crewai-go/tools"
)

func main() {
	if os.Getenv("ORCAROUTER_API_KEY") == "" {
		log.Fatal("ORCAROUTER_API_KEY is not set (create a key at https://www.orcarouter.ai)")
	}

	model := os.Getenv("ORCAROUTER_MODEL")
	if model == "" {
		model = orcarouter.AutoModel
	}

	var opts []orcarouter.Option
	if sid := os.Getenv("ORCAROUTER_SESSION_ID"); sid != "" {
		// Keep every turn of this crew on the same model and prompt cache.
		opts = append(opts, orcarouter.WithSessionID(sid))
	}
	llm := orcarouter.New(model, opts...)

	uppercase := crewai.NewTool(
		"uppercase",
		"Converts the input text to UPPERCASE.",
		func(_ context.Context, in string) (string, error) {
			return strings.ToUpper(in), nil
		},
	)

	analyst := crewai.NewAgent(
		"Financial Analyst",
		"Make accurate calculations and present results",
		"You never calculate in your head: always use the calculator.",
		llm,
	).WithTools(tools.Calculator(), uppercase)

	task := crewai.NewTask(
		"If we invest 1500 with a 12% annual return, what is the value after 1 year? "+
			"Answer in one sentence in UPPERCASE.",
		"A sentence with the final value.",
		analyst,
	)

	crew := crewai.NewCrew([]*crewai.Agent{analyst}, []*crewai.Task{task})
	crew.Verbose = true

	out, err := crew.Kickoff(context.Background(), nil)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("\n=== Result ===")
	fmt.Println(out.Final)
	fmt.Printf("\n(model: %s, completed in %s)\n", llm.Model(), out.Duration)
}
