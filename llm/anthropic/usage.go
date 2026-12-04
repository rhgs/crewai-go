package anthropic

import "github.com/rhgs/crewai-go"

// wireUsage is the Anthropic Messages API "usage" object.
type wireUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

// merge folds a streamed usage object in. Stream counts are cumulative, so
// a non-zero field replaces the previous value (message_delta repeats or
// raises what message_start sent; zero means "not sent").
func (w *wireUsage) merge(o *wireUsage) {
	if o.InputTokens != 0 {
		w.InputTokens = o.InputTokens
	}
	if o.OutputTokens != 0 {
		w.OutputTokens = o.OutputTokens
	}
	if o.CacheCreationInputTokens != 0 {
		w.CacheCreationInputTokens = o.CacheCreationInputTokens
	}
	if o.CacheReadInputTokens != 0 {
		w.CacheReadInputTokens = o.CacheReadInputTokens
	}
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
