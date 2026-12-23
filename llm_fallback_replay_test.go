package crewai_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/anthropic"
	"github.com/rhgs/crewai-go/llm/ollama"
	"github.com/rhgs/crewai-go/llm/openai"
)

// capture serves reply and keeps the last request body.
type capture struct {
	mu   sync.Mutex
	body string
}

func (c *capture) server(t *testing.T, status int, reply string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.body = string(b)
		c.mu.Unlock()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (c *capture) get() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.body
}

// toolHistory is a native tool loop turn as Ollama leaves it: no IDs.
func toolHistory(id string) []crewai.Message {
	return []crewai.Message{
		crewai.UserMessage("find go"),
		{Role: crewai.RoleAssistant, ToolCalls: []crewai.ToolCall{
			{ID: id, Function: crewai.ToolCallFunction{Name: "search", Arguments: json.RawMessage(`{"q":"go"}`)}},
			{ID: id, Function: crewai.ToolCallFunction{Name: "fetch", Arguments: json.RawMessage(`{"u":"x"}`)}},
		}},
		{Role: crewai.RoleTool, ToolName: "fetch", Content: "page"},
		{Role: crewai.RoleTool, ToolName: "search", Content: "results"},
	}
}

func TestFallback_ToolCallReplayAcrossProviders(t *testing.T) {
	var down capture
	primary := ollama.New("llama", ollama.WithBaseURL(down.server(t, 503, `{}`).URL))

	var a capture
	claude := anthropic.New("claude", anthropic.WithAPIKey("k"),
		anthropic.WithBaseURL(a.server(t, 200, `{"content":[{"type":"text","text":"ok"}]}`).URL))
	var o capture
	gpt := openai.New("gpt", openai.WithAPIKey("k"),
		openai.WithBaseURL(o.server(t, 200, `{"choices":[{"message":{"content":"ok"}}]}`).URL))

	for _, tc := range []struct {
		name    string
		backup  crewai.LLM
		cap     *capture
		callKey string
		resKey  string
	}{
		{"anthropic", claude, &a, `"type":"tool_use","id":"%s"`, `"tool_use_id":"%s"`},
		{"openai", gpt, &o, `"id":"%s"`, `"tool_call_id":"%s"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fb, err := crewai.NewFallbackLLM(primary, []crewai.LLM{tc.backup})
			if err != nil {
				t.Fatal(err)
			}
			tl := fb.(crewai.ToolCallingLLM)
			msgs := toolHistory("")
			resp, err := tl.CallWithTools(t.Context(), msgs, nil)
			if err != nil || resp.Content != "ok" {
				t.Fatalf("%+v %v", resp, err)
			}
			body := tc.cap.get()
			// search is call 0 of message 1, fetch call 1; each result
			// is matched by tool name, not by position.
			for _, id := range []string{"call_fb_1_0", "call_fb_1_1"} {
				for _, key := range []string{tc.callKey, tc.resKey} {
					want := strings.Replace(key, "%s", id, 1)
					if !strings.Contains(body, want) {
						t.Errorf("body lacks %s:\n%s", want, body)
					}
				}
			}
			if msgs[1].ToolCalls[0].ID != "" || msgs[2].ToolCallID != "" {
				t.Fatal("caller's messages were modified")
			}
			if strings.Contains(down.get(), "call_fb_") {
				t.Fatal("the primary got synthesized IDs")
			}

			// IDs a provider assigned are sent as they are.
			if _, err := tl.CallWithTools(t.Context(), []crewai.Message{
				crewai.UserMessage("q"),
				{Role: crewai.RoleAssistant, ToolCalls: []crewai.ToolCall{{ID: "call_AbC123", Function: crewai.ToolCallFunction{Name: "search", Arguments: json.RawMessage(`{}`)}}}},
				{Role: crewai.RoleTool, ToolName: "search", ToolCallID: "call_AbC123", Content: "r"},
			}, nil); err != nil {
				t.Fatal(err)
			}
			if body := tc.cap.get(); !strings.Contains(body, "call_AbC123") || strings.Contains(body, "call_fb_") {
				t.Errorf("provider IDs changed:\n%s", body)
			}
		})
	}
}
