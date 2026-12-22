package crewai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// FlowStateChangeKind says how a value differs between two flow states.
type FlowStateChangeKind string

const (
	// FlowStateAdded marks a key present only in the later state.
	FlowStateAdded FlowStateChangeKind = "added"
	// FlowStateRemoved marks a key present only in the earlier state.
	FlowStateRemoved FlowStateChangeKind = "removed"
	// FlowStateChanged marks a value that differs between the states.
	FlowStateChanged FlowStateChangeKind = "changed"
)

// FlowStateChange is one difference between two flow states.
type FlowStateChange struct {
	// Path is a JSON Pointer (RFC 6901) to the value: "/draft/title", with
	// "~" written as "~0" and "/" as "~1" inside keys. "" is the whole
	// state (when it is not an object on both sides).
	Path string              `json:"path"`
	Kind FlowStateChangeKind `json:"kind"`
	// Before and After are the value on each side as compact JSON; Before
	// is empty for an added key and After for a removed one.
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

// MaxFlowStateDepth bounds the nesting of objects and arrays that
// CompareFlowState accepts.
const MaxFlowStateDepth = 64

// CompareFlowState compares two flow states encoded as JSON, as stored in
// FlowCheckpoint.State (D-I1–D-I4). Objects are compared key by key,
// recursively; arrays and scalars are compared as one value, so a change
// inside a list reports the whole list. Numbers are equal when their
// decimal values are (1 = 1.0 = 1e0). Changes are sorted by Path; equal
// states return nil.
//
// It returns an error for invalid JSON, trailing data, or nesting deeper
// than MaxFlowStateDepth.
func CompareFlowState(before, after json.RawMessage) ([]FlowStateChange, error) {
	a, err := decodeFlowState(before)
	if err != nil {
		return nil, fmt.Errorf("crewai: compare flow state: before: %w", err)
	}
	b, err := decodeFlowState(after)
	if err != nil {
		return nil, fmt.Errorf("crewai: compare flow state: after: %w", err)
	}
	var out []FlowStateChange
	diffFlowValue("", a, b, &out)
	slices.SortFunc(out, func(x, y FlowStateChange) int { return strings.Compare(x.Path, y.Path) })
	return out, nil
}

func decodeFlowState(raw json.RawMessage) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("empty state")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data after the state")
	}
	if flowDepth(v, 0) > MaxFlowStateDepth {
		return nil, fmt.Errorf("state nested deeper than %d levels", MaxFlowStateDepth)
	}
	return v, nil
}

// flowDepth returns the nesting depth of v, stopping early past the cap.
func flowDepth(v any, d int) int {
	if d > MaxFlowStateDepth {
		return d
	}
	deepest := d
	switch t := v.(type) {
	case map[string]any:
		deepest = d + 1
		for _, x := range t {
			deepest = max(deepest, flowDepth(x, d+1))
		}
	case []any:
		deepest = d + 1
		for _, x := range t {
			deepest = max(deepest, flowDepth(x, d+1))
		}
	}
	return deepest
}

func diffFlowValue(path string, a, b any, out *[]FlowStateChange) {
	ma, okA := a.(map[string]any)
	mb, okB := b.(map[string]any)
	if okA && okB {
		for k, va := range ma {
			p := path + "/" + escapePointer(k)
			vb, ok := mb[k]
			if !ok {
				*out = append(*out, FlowStateChange{Path: p, Kind: FlowStateRemoved, Before: compactFlowValue(va)})
				continue
			}
			diffFlowValue(p, va, vb, out)
		}
		for k, vb := range mb {
			if _, ok := ma[k]; !ok {
				*out = append(*out, FlowStateChange{Path: path + "/" + escapePointer(k), Kind: FlowStateAdded, After: compactFlowValue(vb)})
			}
		}
		return
	}
	if !flowValuesEqual(a, b) {
		*out = append(*out, FlowStateChange{Path: path, Kind: FlowStateChanged, Before: compactFlowValue(a), After: compactFlowValue(b)})
	}
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

func escapePointer(k string) string { return pointerEscaper.Replace(k) }

// flowValuesEqual compares decoded JSON values; numbers by decimal value.
func flowValuesEqual(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case json.Number:
		y, ok := b.(json.Number)
		return ok && canonicalNumber(string(x)) == canonicalNumber(string(y))
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !flowValuesEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !flowValuesEqual(v, w) {
				return false
			}
		}
		return true
	}
	return false
}

// canonicalNumber writes a JSON number as sign, significant digits and
// exponent, so equal decimal values get equal strings without arbitrary
// precision arithmetic (a huge exponent cannot make it slow).
func canonicalNumber(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mant, expPart := s, ""
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mant, expPart = s[:i], s[i+1:]
	}
	exp := 0
	if expPart != "" {
		e, err := strconv.Atoi(expPart)
		if err != nil || e > 1<<40 || e < -(1<<40) {
			return s // out of range: compare as written
		}
		exp = e
	}
	intPart, frac, _ := strings.Cut(mant, ".")
	digits := intPart + frac
	exp -= len(frac)
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		return "0"
	}
	trimmed := strings.TrimRight(digits, "0")
	exp += len(digits) - len(trimmed)
	sign := ""
	if neg {
		sign = "-"
	}
	return sign + trimmed + "e" + strconv.Itoa(exp)
}

// compactFlowValue re-encodes a decoded value as compact JSON, keeping
// numbers as written and not escaping HTML characters.
func compactFlowValue(v any) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil // decoded JSON always encodes
	}
	return json.RawMessage(bytes.TrimRight(buf.Bytes(), "\n"))
}

// FlowStepChange is a step whose status differs between two checkpoints.
// Before or After is empty when the step exists on one side only (the
// step graph changed).
type FlowStepChange struct {
	Name   string `json:"name"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// FlowCheckpointDiff is what changed between two checkpoints of one run.
type FlowCheckpointDiff struct {
	RunID      string        `json:"run_id"`
	From       int           `json:"from"`
	To         int           `json:"to"`
	FromStatus FlowRunStatus `json:"from_status"`
	ToStatus   FlowRunStatus `json:"to_status"`
	// GraphChanged is true when the step graph fingerprints differ.
	GraphChanged bool              `json:"graph_changed,omitempty"`
	State        []FlowStateChange `json:"state,omitempty"`
	// Steps lists steps whose status changed, in the order of to.Steps,
	// then steps only in from.
	Steps []FlowStepChange `json:"steps,omitempty"`
	// Usage is to.Usage minus from.Usage, field by field (negative when
	// from is the later checkpoint).
	Usage Usage `json:"usage"`
}

// CompareFlowCheckpoints compares two checkpoints of the same run: run
// status, state (CompareFlowState), step statuses and usage. Checkpoints of
// different runs return an error matching ErrFlowMismatch.
func CompareFlowCheckpoints(from, to FlowCheckpoint) (FlowCheckpointDiff, error) {
	d := FlowCheckpointDiff{
		RunID: to.RunID, From: from.Seq, To: to.Seq,
		FromStatus: from.Status, ToStatus: to.Status,
		GraphChanged: from.Fingerprint != to.Fingerprint,
	}
	if from.RunID != to.RunID {
		return d, fmt.Errorf("%w: checkpoints of different runs (%q, %q)", ErrFlowMismatch, from.RunID, to.RunID)
	}
	state, err := CompareFlowState(from.State, to.State)
	if err != nil {
		return d, err
	}
	d.State = state

	before := make(map[string]string, len(from.Steps))
	for _, s := range from.Steps {
		before[s.Name] = s.Status
	}
	seen := make(map[string]bool, len(to.Steps))
	for _, s := range to.Steps {
		seen[s.Name] = true
		if b, ok := before[s.Name]; !ok || b != s.Status {
			d.Steps = append(d.Steps, FlowStepChange{Name: s.Name, Before: b, After: s.Status})
		}
	}
	for _, s := range from.Steps {
		if !seen[s.Name] {
			d.Steps = append(d.Steps, FlowStepChange{Name: s.Name, Before: s.Status})
		}
	}

	d.Usage = to.Usage
	d.Usage.Add(Usage{
		InputTokens: -from.Usage.InputTokens, OutputTokens: -from.Usage.OutputTokens,
		CacheReadTokens: -from.Usage.CacheReadTokens, CacheWriteTokens: -from.Usage.CacheWriteTokens,
		ReasoningTokens: -from.Usage.ReasoningTokens, Requests: -from.Usage.Requests,
	})
	return d, nil
}
