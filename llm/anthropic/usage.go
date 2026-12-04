package anthropic

import "github.com/rhgs/crewai-go"

// wireUsage is the Anthropic Messages API "usage" object.
type wireUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

// toUsage maps the wire object to crewai.Usage. Anthropic's input_tokens
// EXCLUDES both cache reads and cache writes, while crewai.Usage.InputTokens
// includes the cached portion (CacheReadTokens is a subset of it) and
// reports cache writes separately. So cache reads are added back to the
// input; cache writes stay in CacheWriteTokens. Nil maps to zero.
func (w *wireUsage) toUsage() crewai.Usage {
	if w == nil {
		return crewai.Usage{}
	}
	return crewai.Usage{
		InputTokens:      w.InputTokens + w.CacheReadInputTokens,
		OutputTokens:     w.OutputTokens,
		CacheReadTokens:  w.CacheReadInputTokens,
		CacheWriteTokens: w.CacheCreationInputTokens,
	}
}
