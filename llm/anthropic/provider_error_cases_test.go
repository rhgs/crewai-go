package anthropic

import (
	"testing"
	"time"

	"github.com/rhgs/crewai-go"
)

func newPEClient(url string) *Client { return New("m", WithBaseURL(url), WithAPIKey("k")) }

func TestProviderError_Statuses(t *testing.T) {
	pe := func(status int, code, msg string, ra time.Duration) crewai.ProviderError {
		return crewai.ProviderError{Provider: "anthropic", Model: "m", StatusCode: status, Code: code, Message: msg, RetryAfter: ra}
	}
	over := `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`
	runPECases(t, newPEClient, []peCase{
		{"call 529", "call", 529, map[string]string{"Retry-After": "30"}, over, "anthropic: API error: Overloaded", pe(529, "overloaded_error", "Overloaded", 30*time.Second)},
		{"call 503", "call", 503, nil, `{}`, "anthropic: unexpected status 503", pe(503, "", "", 0)},
		{"call 502 html", "call", 502, nil, `<html>`, "anthropic: decoding response (status 502)", pe(502, "", "", 0)},
		{"tools 429", "tools", 429, nil, `{"type":"error","error":{"type":"rate_limit_error","message":"slow"}}`, "anthropic: API error: slow", pe(429, "rate_limit_error", "slow", 0)},
		{"tools 500", "tools", 500, nil, `{}`, "anthropic: unexpected status 500", pe(500, "", "", 0)},
		{"stream 429", "stream", 429, map[string]string{"Retry-After": "4"}, ``, "anthropic: unexpected status 429", pe(429, "", "", 4*time.Second)},
		{"stream error event", "stream", 200, nil, "event: error\ndata: " + over + "\n\n", "anthropic: API error: Overloaded", pe(0, "overloaded_error", "Overloaded", 0)},
		{"stream bad chunk", "stream", 200, nil, "event: content_block_delta\ndata: {nope\n\n", "anthropic: decoding stream chunk", pe(0, "", "", 0)},
		{"search 500", "search", 500, nil, `{}`, "anthropic: web search HTTP 500", pe(500, "", "", 0)},
		{"search html", "search", 502, nil, `<html>`, "anthropic: web search HTTP 502", pe(502, "", "", 0)},
		{"search api error", "search", 400, nil, `{"type":"error","error":{"type":"invalid_request_error","message":"bad"}}`, "anthropic: API error: bad", pe(400, "invalid_request_error", "bad", 0)},
	})
}
