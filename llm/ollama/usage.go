package ollama

import "github.com/rhgs/crewai-go"

// wireCounts holds the token counters Ollama returns on a completed
// (done: true) chat response. Embedded in the response structs.
type wireCounts struct {
	PromptEvalCount int `json:"prompt_eval_count"`
	EvalCount       int `json:"eval_count"`
}

func (w wireCounts) toUsage() crewai.Usage {
	return crewai.Usage{InputTokens: w.PromptEvalCount, OutputTokens: w.EvalCount}
}
