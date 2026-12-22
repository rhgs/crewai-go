package crewai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// ErrPaused is matched with errors.Is by the error of a run that stopped to
// wait for a decision (D-P6). It is not a failure: resume the run with the
// decision (Flow.Resume) once it is available.
var ErrPaused = errors.New("crewai: paused")

// FlowPause is one decision a paused run is waiting for.
type FlowPause struct {
	// Step is the flow step that paused. Empty outside a flow.
	Step string `json:"step,omitempty"`
	// Key identifies what is being asked; feedback is matched by it.
	Key string `json:"key"`
	// Reason is shown to the person who decides.
	Reason string `json:"reason,omitempty"`
	// Detail is context for the decision, such as the tool input
	// PausingApproval asks about. It is stored in checkpoints but never
	// put in events.
	Detail string `json:"detail,omitempty"`
}

// PausedError is the error of a paused call or run. Pause returns one; a
// paused Flow run returns one with RunID and every open pause.
type PausedError struct {
	RunID  string
	Pauses []FlowPause
}

// Pause returns a *PausedError for one decision. Return it from a flow step,
// a hook or an ApproveFunc to stop and wait. key must identify the decision
// so that the same question gets the same key when the step runs again on
// resume; feedback is matched by key (FlowFeedbackFor).
func Pause(key, reason string) error {
	return &PausedError{Pauses: []FlowPause{{Key: key, Reason: reason}}}
}

func (e *PausedError) Error() string {
	var b strings.Builder
	b.WriteString(ErrPaused.Error())
	if e.RunID != "" {
		fmt.Fprintf(&b, ": run %s", e.RunID)
	}
	for i, p := range e.Pauses {
		if i == 0 {
			b.WriteString(": ")
		} else {
			b.WriteString("; ")
		}
		if p.Step != "" {
			b.WriteString(p.Step)
			b.WriteString(": ")
		}
		b.WriteString(p.Key)
		if p.Reason != "" {
			b.WriteString(" (")
			b.WriteString(p.Reason)
			b.WriteString(")")
		}
	}
	return b.String()
}

// Is reports whether target is ErrPaused.
func (e *PausedError) Is(target error) bool { return target == ErrPaused }

// pausedOf returns the *PausedError in err's chain, or nil. A typed-nil
// *PausedError counts as no pause; the error it sits in still applies.
func pausedOf(err error) *PausedError {
	var pe *PausedError
	if errors.As(err, &pe) && pe != nil {
		return pe
	}
	return nil
}

// stopsRun reports whether a tool or model error must stop the whole
// Kickoff instead of being shown to the model: a block or a pause raised
// inside a delegated coworker or the manager (D-H5, D-P6).
func stopsRun(err error) bool {
	return errors.Is(err, ErrBlocked) || errors.Is(err, ErrPaused)
}

// FlowFeedback is the decision for one pause, given to Flow.Resume (D-P8).
type FlowFeedback struct {
	// Key matches FlowPause.Key.
	Key string `json:"key"`
	// Approved is the decision for approvals (PausingApproval).
	Approved bool `json:"approved"`
	// Reason says why; a denied approval shows it to the model.
	Reason string `json:"reason,omitempty"`
	// Text is free input for the step.
	Text string `json:"text,omitempty"`
}

type feedbackKey struct{}

// contextWithFeedback always sets the value, an empty map included, so a
// flow run inside a step never sees its parent's decisions.
func contextWithFeedback(ctx context.Context, fb map[string]FlowFeedback) context.Context {
	if fb == nil {
		fb = map[string]FlowFeedback{}
	}
	return context.WithValue(ctx, feedbackKey{}, fb)
}

// approvalCounter numbers identical tool calls within one step run, so
// each needs its own decision: approving a call once does not approve the
// same call made again later in the run.
type approvalCounter struct {
	mu   sync.Mutex
	seen map[string]int
}

type approvalCounterKey struct{}

// contextWithApprovalCounter gives one step run (or one Kickoff outside a
// flow) fresh call numbers.
func contextWithApprovalCounter(ctx context.Context) context.Context {
	return context.WithValue(ctx, approvalCounterKey{}, &approvalCounter{seen: map[string]int{}})
}

// nextApproval returns the number of this call among identical calls in
// the current step run: 1 for the first.
func nextApproval(ctx context.Context, base string) int {
	c, _ := ctx.Value(approvalCounterKey{}).(*approvalCounter)
	if c == nil {
		return 1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen[base]++
	return c.seen[base]
}

// FlowFeedbackFor returns the feedback given for key when a paused flow run
// was resumed. Steps, hooks and ApproveFuncs call it before pausing:
//
//	if fb, ok := crewai.FlowFeedbackFor(ctx, "publish"); ok {
//	    if !fb.Approved { return errors.New(fb.Reason) }
//	    return publish(ctx, s)
//	}
//	return crewai.Pause("publish", "approve publishing the draft")
func FlowFeedbackFor(ctx context.Context, key string) (FlowFeedback, bool) {
	fb, _ := ctx.Value(feedbackKey{}).(map[string]FlowFeedback)
	f, ok := fb[key]
	return f, ok
}

// PausingApproval is an ApproveFunc for RequireApproval that waits for a
// decision given on Flow.Resume instead of blocking a goroutine (D-P6):
//
//   - with feedback for the call it returns the decision; a denial is
//     reported to the model as `Tool "<name>" blocked: not approved: <reason>`;
//   - without feedback it pauses: the tool does not run, the Kickoff stops
//     with ErrPaused and the flow saves a paused checkpoint.
//
// The pause key is derived from the agent role, the task, the tool, its
// input and how many identical calls came before it in the same step run,
// so the same call gets the same decision when the crew runs again on
// resume, and a decision covers one call only: the same call made again
// pauses again with a new key. reason builds the text shown to the
// approver; nil uses "approve <tool>". FlowPause.Detail holds the tool
// input.
func PausingApproval(reason func(t *ToolInvocation) string) ApproveFunc {
	return func(ctx context.Context, t *ToolInvocation) (bool, error) {
		base := approvalKey(t)
		key := base
		if n := nextApproval(ctx, base); n > 1 {
			key = fmt.Sprintf("%s#%d", base, n)
		}
		if fb, ok := FlowFeedbackFor(ctx, key); ok {
			if fb.Approved {
				return true, nil
			}
			msg := "not approved"
			if fb.Reason != "" {
				msg += ": " + fb.Reason
			}
			return false, Block(msg, ApprovalSource)
		}
		why := "approve " + t.Tool
		if reason != nil {
			if r := reason(t); r != "" {
				why = r
			}
		}
		return false, &PausedError{Pauses: []FlowPause{{Key: key, Reason: why, Detail: t.Input}}}
	}
}

// approvalKey identifies a tool call across runs of the same crew.
func approvalKey(t *ToolInvocation) string {
	h := sha256.New()
	for _, s := range []string{t.Agent, t.Task, t.Tool, t.Input} {
		fmt.Fprintf(h, "%d:%s", len(s), s)
	}
	return "approve:" + t.Tool + ":" + hex.EncodeToString(h.Sum(nil))[:16]
}
