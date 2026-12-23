package openai

import (
	"errors"
	"testing"
	"time"

	"github.com/rhgs/crewai-go"
)

func newPEClient(url string) *Client { return New("m", WithBaseURL(url), WithAPIKey("k")) }

func TestProviderError_Statuses(t *testing.T) {
	pe := func(status int, code, msg string, ra time.Duration) crewai.ProviderError {
		return crewai.ProviderError{Provider: "openai", Model: "m", StatusCode: status, Code: code, Message: msg, RetryAfter: ra}
	}
	rate := `{"error":{"message":"Rate limit reached","type":"requests"}}`
	runPECases(t, newPEClient, []peCase{
		{"call 429", "call", 429, map[string]string{"Retry-After": "7"}, rate, "openai: API error: Rate limit reached", pe(429, "requests", "Rate limit reached", 7*time.Second)},
		{"call 503", "call", 503, nil, `{}`, "openai: unexpected status 503", pe(503, "", "", 0)},
		{"call 502 html", "call", 502, nil, `<html>`, "openai: decoding response (status 502)", pe(502, "", "", 0)},
		{"call quota", "call", 429, nil, `{"error":{"message":"quota","type":"insufficient_quota"}}`, "openai: API error: quota", pe(429, "insufficient_quota", "quota", 0)},
		{"tools 500", "tools", 500, nil, `{}`, "openai: unexpected status 500", pe(500, "", "", 0)},
		{"tools 401", "tools", 401, nil, `{"error":{"message":"bad key","type":"invalid_request_error"}}`, "openai: API error: bad key", pe(401, "invalid_request_error", "bad key", 0)},
		{"stream 429", "stream", 429, map[string]string{"Retry-After": "2"}, ``, "openai: unexpected status 429", pe(429, "", "", 2*time.Second)},
		{"stream error event", "stream", 200, nil, "data: {\"error\":{\"message\":\"overloaded\",\"type\":\"server_error\"}}\n\n", "openai: API error: overloaded", pe(0, "server_error", "overloaded", 0)},
		{"stream bad chunk", "stream", 200, nil, "data: {nope\n\n", "openai: decoding stream chunk", pe(0, "", "", 0)},
		{"search 500", "search", 500, nil, `{}`, "openai: web search HTTP 500", pe(500, "", "", 0)},
		{"search api error", "search", 400, nil, `{"error":{"message":"no search","type":"invalid_request_error"}}`, "openai: API error: no search", pe(400, "invalid_request_error", "no search", 0)},
	})
}

func TestProviderError_ProviderName(t *testing.T) {
	c := New("m", WithBaseURL("http://127.0.0.1:1"), WithAPIKey("k"), WithProviderName("groq"))
	_, err := c.Call(t.Context(), []crewai.Message{crewai.UserMessage("hi")})
	var pe *crewai.ProviderError
	if !errors.As(err, &pe) || pe.Provider != "groq" || err.Error()[:7] != "openai:" {
		t.Fatalf("%v", err)
	}
	if New("m", WithProviderName("")).provider != "openai" {
		t.Fatal("empty name replaced the default")
	}
}
