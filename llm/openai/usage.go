package openai

import "github.com/rhgs/crewai-go"

// wireUsage is the OpenAI-compatible "usage" object. Missing fields decode
// as 0 (gateways often omit the details objects).
type wireUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// toUsage maps the wire object to crewai.Usage. prompt_tokens already
// includes cached_tokens and completion_tokens includes reasoning_tokens,
// which matches the subset semantics of crewai.Usage. Nil maps to zero.
func (w *wireUsage) toUsage() crewai.Usage {
	if w == nil {
		return crewai.Usage{}
	}
	u := crewai.Usage{InputTokens: w.PromptTokens, OutputTokens: w.CompletionTokens}
	if w.PromptTokensDetails != nil {
		u.CacheReadTokens = w.PromptTokensDetails.CachedTokens
	}
	if w.CompletionTokensDetails != nil {
		u.ReasoningTokens = w.CompletionTokensDetails.ReasoningTokens
	}
	return u
}
