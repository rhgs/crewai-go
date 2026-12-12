// Command flow_resume checkpoints a Flow to disk, stops it halfway (as a
// deploy or a crash would) and resumes it from a new Flow value and a new
// store, the way a restarted process would. Offline; no API key needed.
//
//	go run ./examples/flow_resume
//	FLOW_DIR=/tmp/flows go run ./examples/flow_resume   # keep the files
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/rhgs/crewai-go"
)

// articleState is saved as JSON at every barrier: only exported fields
// survive a resume.
type articleState struct {
	Topic   string   `json:"topic"`
	Sources []string `json:"sources"`
	Draft   string   `json:"draft"`
	Status  string   `json:"status"`
}

// runs counts step executions across both "processes", like a side effect.
var runs = map[string]int{}

// buildFlow registers the same steps in both processes: Resume refuses a
// checkpoint written by a different step graph. stop, when set, is called
// after the draft step to simulate a shutdown.
func buildFlow(store crewai.FlowStore, stop func()) *crewai.Flow[articleState] {
	return crewai.NewFlow[articleState]().
		WithStore(store).
		Start("research", func(_ context.Context, s *articleState) error {
			runs["research"]++
			s.Sources = append(s.Sources, "docs/flows.md", "Plan/PLAN.persistence.md")
			return nil
		}).
		Listen("draft", func(_ context.Context, s *articleState) error {
			runs["draft"]++
			s.Draft = fmt.Sprintf("%s, from %d sources.", s.Topic, len(s.Sources))
			if stop != nil {
				stop() // the process is told to shut down
			}
			return nil
		}, "research").
		Listen("publish", func(_ context.Context, s *articleState) error {
			runs["publish"]++
			s.Status = "published"
			return nil
		}, "draft")
}

func main() {
	dir := os.Getenv("FLOW_DIR")
	if dir == "" {
		tmp, err := os.MkdirTemp("", "crewai-flow-resume-")
		if err != nil {
			fail(err)
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		dir = tmp
	}

	// Process 1: runs until the shutdown signal, at the next barrier.
	store, err := crewai.OpenFileFlowStore(dir, crewai.WithFlowKeep(20))
	if err != nil {
		fail(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	res, err := buildFlow(store, cancel).Run(ctx, articleState{Topic: "Checkpointed flows"})
	if !errors.Is(err, context.Canceled) {
		fail(fmt.Errorf("expected an interrupted run, got %v", err))
	}
	fmt.Printf("process 1: stopped after %v, run %s, checkpoint %d\n", stepNames(res.Steps), res.RunID, res.Seq)

	history, err := store.History(context.Background(), res.RunID, 0, 0)
	if err != nil {
		fail(err)
	}
	for _, cp := range history {
		fmt.Printf("  checkpoint %d: %s\n", cp.Seq, cp.Status)
	}

	// Process 2: a new store and a new Flow value resume from the files.
	store2, err := crewai.OpenFileFlowStore(dir, crewai.WithFlowKeep(20))
	if err != nil {
		fail(err)
	}
	res2, err := buildFlow(store2, nil).Resume(context.Background(), res.RunID)
	if err != nil {
		fail(err)
	}
	fmt.Printf("process 2: resumed, finished %v at checkpoint %d\n", stepNames(res2.Steps), res2.Seq)
	fmt.Printf("state: draft=%q status=%q\n", res2.State.Draft, res2.State.Status)
	fmt.Printf("step runs: research=%d draft=%d publish=%d\n", runs["research"], runs["draft"], runs["publish"])

	// A finished run cannot be resumed again.
	if _, err := buildFlow(store2, nil).Resume(context.Background(), res.RunID); errors.Is(err, crewai.ErrFlowCompleted) {
		fmt.Println("resume again:", err)
	}
}

func stepNames(steps []crewai.FlowStepTrace) []string {
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		out = append(out, s.Name)
	}
	return out
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
