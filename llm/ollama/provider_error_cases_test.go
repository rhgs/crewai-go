package ollama

import (
	"testing"
	"time"

	"github.com/rhgs/crewai-go"
)

func newPEClient(url string) *Client { return New("m", WithBaseURL(url)) }

func TestProviderError_Statuses(t *testing.T) {
	pe := func(status int, msg string, ra time.Duration) crewai.ProviderError {
		return crewai.ProviderError{Provider: "ollama", Model: "m", StatusCode: status, Message: msg, RetryAfter: ra}
	}
	runPECases(t, newPEClient, []peCase{
		{"call 404", "call", 404, nil, `{"error":"model 'm' not found"}`, "ollama: API error: model 'm' not found", pe(404, "model 'm' not found", 0)},
		{"call 503", "call", 503, map[string]string{"Retry-After": "5"}, `{}`, "ollama: unexpected status 503", pe(503, "", 5*time.Second)},
		{"call 502 html", "call", 502, nil, `<html>`, "ollama: decoding response (status 502)", pe(502, "", 0)},
		{"tools 500", "tools", 500, nil, `{"error":"boom"}`, "ollama: API error: boom", pe(500, "boom", 0)},
		{"stream 429", "stream", 429, nil, ``, "ollama: unexpected status 429", pe(429, "", 0)},
		{"stream error line", "stream", 200, nil, "{\"error\":\"out of memory\"}\n", "ollama: API error: out of memory", pe(0, "out of memory", 0)},
		{"stream bad line", "stream", 200, nil, "{nope\n", "ollama: decoding stream chunk", pe(0, "", 0)},
		{"search 500", "search", 500, nil, `{}`, "ollama: web search HTTP 500", pe(500, "", 0)},
		{"search html", "search", 200, nil, `<html>`, "ollama: decoding web search response", pe(200, "", 0)},
	})
}
