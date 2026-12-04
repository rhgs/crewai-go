package orcarouter_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/orcarouter"
)

type record struct {
	path   string
	header http.Header
	body   map[string]any
}

func recordServer(t *testing.T, status int, response string) (*httptest.Server, *record) {
	t.Helper()
	rec := &record{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.path = r.URL.Path
		rec.header = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &rec.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func TestDefaultBaseURL(t *testing.T) {
	if orcarouter.DefaultBaseURL != "https://api.orcarouter.ai/v1" {
		t.Fatalf("DefaultBaseURL = %q", orcarouter.DefaultBaseURL)
	}
	if orcarouter.AutoModel != "orcarouter/auto" {
		t.Fatalf("AutoModel = %q", orcarouter.AutoModel)
	}
}

func TestEnvAPIKey(t *testing.T) {
	t.Setenv("ORCAROUTER_API_KEY", "sk-orca-test")
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"hello"}}]}`)

	llm := orcarouter.New("openai/gpt-6.2-sol", orcarouter.WithBaseURL(srv.URL))
	out, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if out != "hello" {
		t.Errorf("out = %q", out)
	}
	if rec.path != "/chat/completions" {
		t.Errorf("path = %q", rec.path)
	}
	if got := rec.header.Get("Authorization"); got != "Bearer sk-orca-test" {
		t.Errorf("Authorization = %q", got)
	}
	if got, _ := rec.body["model"].(string); got != "openai/gpt-6.2-sol" {
		t.Errorf("model = %q", got)
	}
}

func TestMissingKey(t *testing.T) {
	t.Setenv("ORCAROUTER_API_KEY", "")
	llm := orcarouter.New("orcarouter/auto", orcarouter.WithBaseURL("http://127.0.0.1:1"))
	_, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")})
	if err == nil || !strings.Contains(err.Error(), "ORCAROUTER_API_KEY") {
		t.Fatalf("err = %v, want ORCAROUTER_API_KEY hint", err)
	}
}

func TestNewAuto(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.NewAuto(orcarouter.WithAPIKey("sk-orca-x"), orcarouter.WithBaseURL(srv.URL))
	if llm.Model() != orcarouter.AutoModel {
		t.Errorf("Model() = %q", llm.Model())
	}
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	if got, _ := rec.body["model"].(string); got != orcarouter.AutoModel {
		t.Errorf("model = %q", got)
	}
}

func TestSessionID(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL(srv.URL),
		orcarouter.WithSessionID("conv-42"),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	if got := rec.header.Get("X-OrcaRouter-Session-Id"); got != "conv-42" {
		t.Errorf("session header = %q", got)
	}
}

func TestFallbackModels(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL(srv.URL),
		orcarouter.WithFallbackModels("openai/gpt-6.2-sol", "anthropic/claude-opus-4.8"),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	eb, ok := rec.body["extra_body"].(map[string]any)
	if !ok {
		t.Fatalf("extra_body missing or wrong type: %#v", rec.body["extra_body"])
	}
	if eb["route"] != "fallback" {
		t.Errorf("route = %v", eb["route"])
	}
	models, ok := eb["models"].([]any)
	if !ok || len(models) != 2 {
		t.Fatalf("models = %#v", eb["models"])
	}
	if models[0] != "openai/gpt-6.2-sol" || models[1] != "anthropic/claude-opus-4.8" {
		t.Errorf("models = %#v", models)
	}
}

func TestWithHeaders(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)
	llm := orcarouter.New("orcarouter/auto",
		orcarouter.WithAPIKey("k"),
		orcarouter.WithBaseURL(srv.URL),
		orcarouter.WithHeaders(map[string]string{"X-Title": "crewai-go"}),
	)
	if _, err := llm.Call(context.Background(), []crewai.Message{crewai.UserMessage("hi")}); err != nil {
		t.Fatalf("error: %v", err)
	}
	if got := rec.header.Get("X-Title"); got != "crewai-go" {
		t.Errorf("X-Title = %q", got)
	}
}

func TestCallWithTools(t *testing.T) {
	srv, rec := recordServer(t, http.StatusOK, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"q\":\"go\"}"}}]}}]}`)
	llm := orcarouter.New("openai/gpt-6.2-sol", orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))

	tools := []crewai.ToolSpec{{
		Type: "function",
		Function: crewai.ToolFunction{
			Name:        "lookup",
			Description: "Looks something up",
			Parameters:  json.RawMessage(`{"type":"object"}`),
		},
	}}
	resp, err := llm.CallWithTools(context.Background(), []crewai.Message{crewai.UserMessage("find")}, tools)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Function.Name != "lookup" {
		t.Fatalf("tool calls = %#v", resp.ToolCalls)
	}
	if string(resp.ToolCalls[0].Function.Arguments) != `{"q":"go"}` {
		t.Errorf("arguments = %s", resp.ToolCalls[0].Function.Arguments)
	}
	if _, ok := rec.body["tools"]; !ok {
		t.Errorf("tools missing from request body")
	}
}

func TestCallStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	llm := orcarouter.New("orcarouter/auto", orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))
	out, err := crewai.CollectStream(context.Background(), llm.CallStream(context.Background(), []crewai.Message{crewai.UserMessage("hi")}))
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if out != "hello" {
		t.Errorf("out = %q", out)
	}
}

func TestWebSearch(t *testing.T) {
	srv, _ := recordServer(t, http.StatusOK, `{"choices":[{"message":{"content":"answer","annotations":[{"type":"url_citation","url_citation":{"url":"https://example.com","title":"Example"}}]}}]}`)
	llm := orcarouter.New("openai/gpt-5-search-api", orcarouter.WithAPIKey("k"), orcarouter.WithBaseURL(srv.URL))

	hits, err := llm.WebSearch(context.Background(), "go", 3)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(hits) != 1 || hits[0].URL != "https://example.com" || hits[0].Title != "Example" {
		t.Fatalf("hits = %#v", hits)
	}
}
