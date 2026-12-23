package crewai_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

func TestFallback_InCrew(t *testing.T) {
	down := &mock.LLM{ModelName: "primary", Handler: func(context.Context, []crewai.Message) (string, error) {
		return "", &crewai.ProviderError{Provider: "openai", StatusCode: 503, Err: errors.New("openai: unexpected status 503")}
	}}
	up := mock.New("Final Answer: done")
	up.ModelName = "backup"
	llm, err := crewai.NewFallbackLLM(down, []crewai.LLM{up})
	if err != nil {
		t.Fatal(err)
	}
	agent := crewai.NewAgent("Writer", "write", "careful", llm)
	task := crewai.NewTask("Write.", "Text.", agent)
	var mu sync.Mutex
	var evs []crewai.CrewEvent
	out, err := crewai.NewCrew([]*crewai.Agent{agent}, []*crewai.Task{task}).
		WithEvents(func(e crewai.CrewEvent) { mu.Lock(); evs = append(evs, e); mu.Unlock() }).
		Kickoff(t.Context(), nil)
	if err != nil || out.Final != "done" {
		t.Fatalf("%+v %v", out, err)
	}
	var fallback, served bool
	for _, e := range evs {
		if e.Type == crewai.EventLLMFallback && e.Agent == "Writer" && e.Attrs["reason"] == "status 503" {
			fallback = true
		}
		if e.Type == crewai.EventLLMCallCompleted && e.Attrs["served_by"] == "backup" && e.Attrs["model"] == "primary" {
			served = true
		}
	}
	if !fallback || !served || down.Calls() != 1 || up.Calls() != 1 {
		t.Fatalf("fallback=%v served=%v calls=%d/%d", fallback, served, down.Calls(), up.Calls())
	}
}
