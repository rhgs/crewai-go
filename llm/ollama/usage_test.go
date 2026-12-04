package ollama_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/ollama"
)

func TestUsage_CallAndCallWithTools(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want crewai.Usage
	}{
		"counts":    {`{"message":{"role":"assistant","content":"ok"},"done":true,"prompt_eval_count":26,"eval_count":9}`, crewai.Usage{InputTokens: 26, OutputTokens: 9, Requests: 1}},
		"no counts": {`{"message":{"role":"assistant","content":"ok"},"done":true}`, crewai.Usage{}},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			llm := ollama.New("llama3", ollama.WithBaseURL(srv.URL))
			for _, call := range []func(ctx context.Context) error{
				func(ctx context.Context) error {
					_, err := llm.Call(ctx, []crewai.Message{crewai.UserMessage("hi")})
					return err
				},
				func(ctx context.Context) error {
					_, err := llm.CallWithTools(ctx, []crewai.Message{crewai.UserMessage("hi")}, nil)
					return err
				},
			} {
				c := &crewai.UsageCollector{}
				if err := call(crewai.ContextWithUsage(context.Background(), c)); err != nil {
					t.Fatal(err)
				}
				if c.Total() != tc.want {
					t.Fatalf("usage = %+v, want %+v", c.Total(), tc.want)
				}
			}
		})
	}
}
