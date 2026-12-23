// Command flow_approval pauses a Flow for a human decision without keeping
// a goroutine waiting: a crew's agent asks to run a "publish" tool, the
// PausingApproval hook stops the run and the flow saves a paused
// checkpoint. Later (here: a new Flow value and store, as a restarted
// process would use) the decision is passed to Resume and the crew runs
// again; the tool runs only once, after approval. Offline; no API key.
//
//	go run ./examples/flow_approval
//	go run ./examples/flow_approval -deny          # reject instead
//	FLOW_DIR=/tmp/flows go run ./examples/flow_approval
//	go run ./cmd/crewai-flow states /tmp/flows RUNID   # inspect the run
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/rhgs/crewai-go"
	"github.com/rhgs/crewai-go/llm/mock"
)

type releaseState struct {
	Notes  string `json:"notes"`
	Result string `json:"result"`
}

var published int // side effects of the tool

// buildFlow is the same in both "processes": Resume refuses a checkpoint
// written by a different step graph.
func buildFlow(store crewai.FlowStore) *crewai.Flow[releaseState] {
	return crewai.NewFlow[releaseState]().
		WithStore(store).
		Start("notes", func(_ context.Context, s *releaseState) error {
			s.Notes = "v1.4.0: flow checkpoints, resume and pause"
			return nil
		}).
		Listen("release", func(ctx context.Context, s *releaseState) error {
			// The crew is built inside the step, so it runs again from
			// scratch on resume and the approval is found by its key.
			out, err := releaseCrew(s.Notes).Kickoff(ctx, nil)
			if err != nil {
				return err // a *PausedError pauses the flow here
			}
			s.Result = out.Final
			return nil
		}, "notes")
}

func releaseCrew(notes string) *crewai.Crew {
	publish := crewai.NewTool("publish", "Publish release notes.", func(_ context.Context, in string) (string, error) {
		published++
		return "published: " + in, nil
	})
	// The scripted model asks for the tool, then answers with what it saw.
	llm := &mock.LLM{Handler: func(_ context.Context, msgs []crewai.Message) (string, error) {
		last := msgs[len(msgs)-1].Content
		if len(msgs) <= 2 {
			return "Action: publish\nAction Input: " + notes, nil
		}
		return "Final Answer: " + strings.TrimPrefix(last, "Observation: "), nil
	}}
	agent := crewai.NewAgent("Release manager", "Ship releases", "Careful", llm).WithTools(publish)
	task := crewai.NewTask("Publish the release notes.", "The publish result.", agent)
	return crewai.NewCrew([]*crewai.Agent{agent}, []*crewai.Task{task}).
		WithHooks(crewai.RequireApproval([]string{"publish"}, crewai.PausingApproval(
			func(t *crewai.ToolInvocation) string { return "publish these notes?" })))
}

func main() {
	deny := flag.Bool("deny", false, "reject the publish request")
	flag.Parse()
	dir := os.Getenv("FLOW_DIR")
	if dir == "" {
		tmp, err := os.MkdirTemp("", "crewai-flow-approval-")
		if err != nil {
			fail(err)
		}
		defer os.RemoveAll(tmp)
		dir = tmp
	}
	ctx := context.Background()

	// Process 1: runs until the agent asks to publish.
	store, err := crewai.OpenFileFlowStore(dir)
	if err != nil {
		fail(err)
	}
	res, err := buildFlow(store).Run(ctx, releaseState{})
	if !errors.Is(err, crewai.ErrPaused) {
		fail(fmt.Errorf("expected a pause, got %v", err))
	}
	fmt.Printf("run %s paused at checkpoint %d (tool ran %d times)\n", res.RunID, res.Seq, published)
	for _, p := range res.Paused {
		fmt.Printf("  waiting: step=%s reason=%q input=%q\n", p.Step, p.Reason, p.Detail)
	}

	// ...a person decides, maybe hours later, in another process...
	decision := crewai.FlowFeedback{Key: res.Paused[0].Key, Approved: !*deny}
	if *deny {
		decision.Reason = "wait for the changelog review"
	}

	// Process 2: a new store and Flow resume with the decision.
	store2, err := crewai.OpenFileFlowStore(dir)
	if err != nil {
		fail(err)
	}
	res2, err := buildFlow(store2).Resume(ctx, res.RunID, decision)
	if err != nil {
		fail(err)
	}
	fmt.Printf("resumed: approved=%v result=%q (tool ran %d times)\n", decision.Approved, res2.State.Result, published)

	// What changed between the pause and the end of the run. The same
	// report from the shell: crewai-flow diff "$FLOW_DIR" RUNID FROM TO
	paused, err := store2.Load(ctx, res.RunID, res.Seq)
	if err != nil {
		fail(err)
	}
	last, err := store2.Load(ctx, res.RunID, 0)
	if err != nil {
		fail(err)
	}
	d, err := crewai.CompareFlowCheckpoints(paused, last)
	if err != nil {
		fail(err)
	}
	fmt.Printf("checkpoint %d (%s) -> %d (%s):\n", d.From, d.FromStatus, d.To, d.ToStatus)
	for _, c := range d.State {
		fmt.Printf("  %s %s: %s -> %s\n", c.Kind, c.Path, c.Before, c.After)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
