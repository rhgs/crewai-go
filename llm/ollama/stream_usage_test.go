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

func TestStreamUsage_FinalObject(t *testing.T) {
	body := `{"message":{"content":"he"},"done":false}` + "\n" +
		`{"message":{"content":"llo"},"done":false}` + "\n" +
		`{"message":{"content":""},"done":true,"prompt_eval_count":12,"eval_count":4}` + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	llm := ollama.New("llama3", ollama.WithBaseURL(srv.URL))
	c := &crewai.UsageCollector{}
	ctx := crewai.ContextWithUsage(context.Background(), c)
	want := crewai.Usage{InputTokens: 12, OutputTokens: 4, Requests: 1}
	for chunk := range llm.CallStream(ctx, []crewai.Message{crewai.UserMessage("hi")}) {
		if chunk.Err != nil {
			t.Fatal(chunk.Err)
		}
		if chunk.Done && c.Total() != want {
			t.Fatalf("at Done usage = %+v, want %+v", c.Total(), want)
		}
	}
	if c.Total() != want {
		t.Fatalf("usage = %+v, want %+v", c.Total(), want)
	}
}
