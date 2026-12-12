package crewai

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
)

// FlowRunStatus is the state of a flow run recorded in a checkpoint.
type FlowRunStatus string

const (
	// FlowRunning marks a checkpoint taken while the run was in progress.
	// A run whose latest checkpoint is still running crashed or was killed;
	// it can be resumed.
	FlowRunning FlowRunStatus = "running"
	// FlowInterrupted marks a run stopped by ctx cancellation at a barrier.
	FlowInterrupted FlowRunStatus = "interrupted"
	// FlowFailed marks a run stopped by a step error (fail-fast). Resuming
	// it runs the failed steps again.
	FlowFailed FlowRunStatus = "failed"
	// FlowPaused marks a run waiting for decisions (Pauses); resume it with
	// feedback for each of them.
	FlowPaused FlowRunStatus = "paused"
	// FlowCompleted marks a finished run. It cannot be resumed.
	FlowCompleted FlowRunStatus = "completed"
)

// flowCheckpointVersion is the FlowCheckpoint format written by this
// version of the library.
const flowCheckpointVersion = 1

// FlowStepStatus is the recorded status of one step in a checkpoint.
type FlowStepStatus struct {
	Name string `json:"name"`
	// Status is "pending", "done", "failed" or "skipped".
	Status string `json:"status"`
	// Routes is the selection of a router that finished, sorted. Empty
	// for listen steps and for routers that selected nothing.
	Routes []string `json:"routes,omitempty"`
}

// FlowCheckpoint is a snapshot of a flow run taken at a barrier (D-P1):
// no step is running, so State is consistent. Checkpoints of one run share
// RunID and have consecutive Seq values starting at 1.
//
// State is the JSON encoding of the flow's state S (D-P2): only exported
// fields are kept. It may hold sensitive data; see FlowStore.
type FlowCheckpoint struct {
	Version     int               `json:"v"`
	RunID       string            `json:"run_id"`
	Seq         int               `json:"seq"`
	Time        time.Time         `json:"time"`
	Status      FlowRunStatus     `json:"status"`
	Fingerprint string            `json:"fingerprint"`
	State       json.RawMessage   `json:"state"`
	Steps       []FlowStepStatus  `json:"steps"`
	Traces      []FlowStepTrace   `json:"traces,omitempty"`
	Errors      map[string]string `json:"errors,omitempty"`
	Usage       Usage             `json:"usage"`
	// Pauses are the open decisions of a paused run.
	Pauses []FlowPause `json:"pauses,omitempty"`
	// Feedback is every decision given on resume so far, kept so steps
	// that run again get them (D-P8).
	Feedback []FlowFeedback `json:"feedback,omitempty"`
}

// clone returns a deep copy, so a store never shares memory with callers.
func (cp FlowCheckpoint) clone() FlowCheckpoint {
	cp.State = slices.Clone(cp.State)
	steps := make([]FlowStepStatus, len(cp.Steps))
	for i, s := range cp.Steps {
		s.Routes = slices.Clone(s.Routes)
		steps[i] = s
	}
	cp.Steps = steps
	cp.Traces = slices.Clone(cp.Traces)
	cp.Errors = maps.Clone(cp.Errors)
	cp.Pauses = slices.Clone(cp.Pauses)
	cp.Feedback = slices.Clone(cp.Feedback)
	return cp
}

// FlowStore persists flow checkpoints (D-P3). Implementations must be
// safe for concurrent use.
//
// Checkpoints hold the flow state, which may include prompts, tool output
// and other sensitive data: store them with the same care as the data
// itself. A custom store may encrypt them.
type FlowStore interface {
	// Save appends cp. It must return an error matching ErrFlowConflict
	// unless cp.Seq is exactly one more than the last Seq saved for
	// cp.RunID (1 for a new run). This optimistic check makes concurrent
	// resumes of one run fail instead of interleaving (D-P10).
	Save(ctx context.Context, cp FlowCheckpoint) error
	// Load returns the checkpoint seq of runID, or the latest when
	// seq <= 0. It returns an error matching ErrFlowNotFound when there is
	// none.
	Load(ctx context.Context, runID string, seq int) (FlowCheckpoint, error)
	// History returns up to limit checkpoints of runID with Seq > after,
	// oldest first (D-P12). A limit <= 0 means 50; limits above 500 are
	// capped at 500. An unknown run returns an empty slice.
	History(ctx context.Context, runID string, after, limit int) ([]FlowCheckpoint, error)
}

const (
	defaultFlowHistoryLimit = 50
	maxFlowHistoryLimit     = 500
	maxFlowRunIDLen         = 128
)

func flowHistoryLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultFlowHistoryLimit
	case limit > maxFlowHistoryLimit:
		return maxFlowHistoryLimit
	}
	return limit
}

// validFlowRunID accepts 1–128 ASCII letters, digits, '-' and '_'. Run IDs
// become file names in FileFlowStore, so nothing else is allowed.
func validFlowRunID(id string) error {
	if id == "" || len(id) > maxFlowRunIDLen {
		return fmt.Errorf("%w: invalid run id length", ErrFlowStore)
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return fmt.Errorf("%w: invalid run id %q", ErrFlowStore, id)
		}
	}
	return nil
}

// MemoryFlowStore keeps checkpoints in memory. It is meant for tests and
// for runs that only need to survive a cancellation inside one process.
type MemoryFlowStore struct {
	mu   sync.Mutex
	runs map[string][]FlowCheckpoint
}

// NewMemoryFlowStore returns an empty in-memory FlowStore.
func NewMemoryFlowStore() *MemoryFlowStore {
	return &MemoryFlowStore{runs: map[string][]FlowCheckpoint{}}
}

// Save implements FlowStore.
func (m *MemoryFlowStore) Save(ctx context.Context, cp FlowCheckpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validFlowRunID(cp.RunID); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.runs[cp.RunID]
	last := 0
	if len(list) > 0 {
		last = list[len(list)-1].Seq
	}
	if cp.Seq != last+1 {
		return fmt.Errorf("%w: run %s: seq %d after %d", ErrFlowConflict, cp.RunID, cp.Seq, last)
	}
	m.runs[cp.RunID] = append(list, cp.clone())
	return nil
}

// Load implements FlowStore.
func (m *MemoryFlowStore) Load(ctx context.Context, runID string, seq int) (FlowCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return FlowCheckpoint{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.runs[runID]
	if len(list) == 0 {
		return FlowCheckpoint{}, fmt.Errorf("%w: run %s", ErrFlowNotFound, runID)
	}
	if seq <= 0 {
		return list[len(list)-1].clone(), nil
	}
	for _, cp := range list {
		if cp.Seq == seq {
			return cp.clone(), nil
		}
	}
	return FlowCheckpoint{}, fmt.Errorf("%w: run %s seq %d", ErrFlowNotFound, runID, seq)
}

// History implements FlowStore.
func (m *MemoryFlowStore) History(ctx context.Context, runID string, after, limit int) ([]FlowCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit = flowHistoryLimit(limit)
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []FlowCheckpoint{}
	for _, cp := range m.runs[runID] {
		if cp.Seq <= after {
			continue
		}
		out = append(out, cp.clone())
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// flowStatusNames maps internal step statuses to their checkpoint names.
var flowStatusNames = [...]string{
	stPending: "pending",
	stDone:    "done",
	stFailed:  "failed",
	stSkipped: "skipped",
}

func parseFlowStatus(s string) (flowStatus, error) {
	for i, name := range flowStatusNames {
		if name == s {
			return flowStatus(i), nil
		}
	}
	return 0, fmt.Errorf("%w: unknown step status %q", ErrFlowMismatch, s)
}

// fingerprint identifies the step graph (D-P9): names, kinds, start marks
// and deps, in registration order. Step function bodies are not part of it.
func (f *Flow[S]) fingerprint() string {
	// Every field is length-prefixed, so no step name can make two
	// different graphs encode the same way.
	h := sha256.New()
	var buf [binary.MaxVarintLen64]byte
	num := func(n int) { h.Write(buf[:binary.PutUvarint(buf[:], uint64(n))]) }
	str := func(s string) { num(len(s)); h.Write([]byte(s)) }
	num(len(f.nodes))
	for _, n := range f.nodes {
		str(n.name)
		num(int(n.kind))
		start := 0
		if n.start {
			start = 1
		}
		num(start)
		num(len(n.deps))
		for _, d := range n.deps {
			str(d)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// errFlowStore wraps a store or encoding error in ErrFlowStore.
func errFlowStore(op string, err error) error {
	if errors.Is(err, ErrFlowStore) {
		return err
	}
	return fmt.Errorf("%w: %s: %w", ErrFlowStore, op, err)
}
