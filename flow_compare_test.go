package crewai_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rhgs/crewai-go"
)

func changesString(cs []crewai.FlowStateChange) string {
	var parts []string
	for _, c := range cs {
		parts = append(parts, string(c.Kind)+" "+c.Path+" "+string(c.Before)+"->"+string(c.After))
	}
	return strings.Join(parts, "\n")
}

func TestCompareFlowState(t *testing.T) {
	cases := []struct {
		name, before, after, want string
	}{
		{"equal", `{"a":1,"b":[1,2]}`, `{"b":[1,2],"a":1}`, ""},
		{"numbers by value", `{"n":1,"m":100,"z":0,"neg":-0.50}`, `{"n":1.0,"m":1e2,"z":-0.0,"neg":-5e-1}`, ""},
		{"added removed changed", `{"status":"draft","words":120,"tmp":true}`, `{"status":"approved","words":150,"reviewer":"qa"}`,
			"added /reviewer ->\"qa\"\nchanged /status \"draft\"->\"approved\"\nremoved /tmp true->\nchanged /words 120->150"},
		{"nested", `{"doc":{"title":"a","meta":{"v":1}}}`, `{"doc":{"title":"a","meta":{"v":2}}}`, "changed /doc/meta/v 1->2"},
		{"arrays are one value", `{"l":[1,2,3]}`, `{"l":[1,9,3]}`, "changed /l [1,2,3]->[1,9,3]"},
		{"type change", `{"x":{"a":1}}`, `{"x":[1]}`, "changed /x {\"a\":1}->[1]"},
		{"pointer escaping", `{"a/b":1,"c~d":1}`, `{"a/b":2,"c~d":2}`, "changed /a~1b 1->2\nchanged /c~0d 1->2"},
		{"root scalar", `1`, `2`, "changed  1->2"},
		{"null vs missing", `{"a":null}`, `{}`, "removed /a null->"},
		{"html kept", `{"h":"<b>"}`, `{"h":"&"}`, "changed /h \"<b>\"->\"&\""},
		{"big numbers exact", `{"n":12345678901234567890}`, `{"n":12345678901234567891}`, "changed /n 12345678901234567890->12345678901234567891"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := crewai.CompareFlowState(json.RawMessage(c.before), json.RawMessage(c.after))
			if err != nil {
				t.Fatal(err)
			}
			if c.want == "" && got != nil {
				t.Fatalf("want nil, got %v", got)
			}
			if s := changesString(got); s != c.want {
				t.Fatalf("got\n%s\nwant\n%s", s, c.want)
			}
		})
	}
}

func TestCompareFlowState_Errors(t *testing.T) {
	deep := strings.Repeat("[", crewai.MaxFlowStateDepth+1) + strings.Repeat("]", crewai.MaxFlowStateDepth+1)
	okDeep := strings.Repeat("[", crewai.MaxFlowStateDepth) + strings.Repeat("]", crewai.MaxFlowStateDepth)
	for _, bad := range []string{"", "  ", "{", `{"a":1} {}`, `{"a":1}x`, deep} {
		if _, err := crewai.CompareFlowState(json.RawMessage(bad), json.RawMessage(`{}`)); err == nil {
			t.Errorf("before %q: want error", bad)
		}
		if _, err := crewai.CompareFlowState(json.RawMessage(`{}`), json.RawMessage(bad)); err == nil {
			t.Errorf("after %q: want error", bad)
		}
	}
	if _, err := crewai.CompareFlowState(json.RawMessage(okDeep), json.RawMessage(okDeep)); err != nil {
		t.Fatalf("depth %d must be accepted: %v", crewai.MaxFlowStateDepth, err)
	}
	// A huge exponent compares as written, quickly.
	got, err := crewai.CompareFlowState(json.RawMessage(`{"n":1e999999999999999999}`), json.RawMessage(`{"n":1e999999999999999999}`))
	if err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
}

func TestCompareFlowCheckpoints(t *testing.T) {
	from := crewai.FlowCheckpoint{RunID: "r1", Seq: 3, Status: crewai.FlowPaused, Fingerprint: "f",
		State: json.RawMessage(`{"status":"draft"}`),
		Steps: []crewai.FlowStepStatus{{Name: "draft", Status: "done"}, {Name: "approve", Status: "pending"}, {Name: "old", Status: "done"}},
		Usage: crewai.Usage{InputTokens: 100, OutputTokens: 10, Requests: 1}}
	to := crewai.FlowCheckpoint{RunID: "r1", Seq: 6, Status: crewai.FlowCompleted, Fingerprint: "g",
		State: json.RawMessage(`{"status":"approved"}`),
		Steps: []crewai.FlowStepStatus{{Name: "draft", Status: "done"}, {Name: "approve", Status: "done"}, {Name: "publish", Status: "done"}},
		Usage: crewai.Usage{InputTokens: 160, OutputTokens: 25, CacheReadTokens: 5, Requests: 3}}
	d, err := crewai.CompareFlowCheckpoints(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if d.RunID != "r1" || d.From != 3 || d.To != 6 || d.FromStatus != crewai.FlowPaused || d.ToStatus != crewai.FlowCompleted || !d.GraphChanged {
		t.Fatalf("header %+v", d)
	}
	if changesString(d.State) != `changed /status "draft"->"approved"` {
		t.Fatalf("state %s", changesString(d.State))
	}
	want := []crewai.FlowStepChange{{Name: "approve", Before: "pending", After: "done"}, {Name: "publish", After: "done"}, {Name: "old", Before: "done"}}
	if len(d.Steps) != len(want) {
		t.Fatalf("steps %+v", d.Steps)
	}
	for i := range want {
		if d.Steps[i] != want[i] {
			t.Fatalf("steps %+v", d.Steps)
		}
	}
	if d.Usage != (crewai.Usage{InputTokens: 60, OutputTokens: 15, CacheReadTokens: 5, Requests: 2}) {
		t.Fatalf("usage %+v", d.Usage)
	}
	if _, err := json.Marshal(d); err != nil {
		t.Fatal(err)
	}

	other := to
	other.RunID = "r2"
	if _, err := crewai.CompareFlowCheckpoints(from, other); !errors.Is(err, crewai.ErrFlowMismatch) {
		t.Fatalf("%v", err)
	}
	bad := to
	bad.State = json.RawMessage(`{`)
	if _, err := crewai.CompareFlowCheckpoints(from, bad); err == nil {
		t.Fatal("invalid state must fail")
	}
}

// Checkpoints written by a real run compare as expected.
func TestCompareFlowCheckpoints_RealRun(t *testing.T) {
	ctx := t.Context()
	store := crewai.NewMemoryFlowStore()
	type st struct {
		Log  []string `json:"log"`
		Done bool     `json:"done"`
	}
	f := crewai.NewFlow[st]().WithStore(store).
		Start("a", func(_ context.Context, s *st) error { s.Log = append(s.Log, "a"); return nil }).
		Listen("b", func(_ context.Context, s *st) error { s.Done = true; return nil }, "a")
	res, err := f.Run(ctx, st{})
	if err != nil {
		t.Fatal(err)
	}
	first, _ := store.Load(ctx, res.RunID, 1)
	last, _ := store.Load(ctx, res.RunID, 0)
	d, err := crewai.CompareFlowCheckpoints(first, last)
	if err != nil {
		t.Fatal(err)
	}
	if changesString(d.State) != "changed /done false->true\nchanged /log null->[\"a\"]" || len(d.Steps) != 2 || d.GraphChanged {
		t.Fatalf("%s %+v", changesString(d.State), d)
	}
}

func FuzzCompareFlowState(f *testing.F) {
	f.Add(`{"a":1}`, `{"a":2,"b":[1]}`)
	f.Add(`[1,{"x":null}]`, `"s"`)
	f.Add(`{"n":1.0e3}`, `{"n":1000}`)
	f.Fuzz(func(t *testing.T, a, b string) {
		ab, errA := crewai.CompareFlowState(json.RawMessage(a), json.RawMessage(b))
		ba, errB := crewai.CompareFlowState(json.RawMessage(b), json.RawMessage(a))
		if (errA == nil) != (errB == nil) {
			t.Fatalf("asymmetric errors: %v / %v", errA, errB)
		}
		if errA != nil {
			return
		}
		if self, err := crewai.CompareFlowState(json.RawMessage(a), json.RawMessage(a)); err != nil || self != nil {
			t.Fatalf("compare(a,a) = %v, %v", self, err)
		}
		if len(ab) != len(ba) {
			t.Fatalf("asymmetric: %d vs %d", len(ab), len(ba))
		}
		for i := range ab {
			if ab[i].Path != ba[i].Path {
				t.Fatalf("paths differ: %q %q", ab[i].Path, ba[i].Path)
			}
			if i > 0 && ab[i-1].Path > ab[i].Path {
				t.Fatal("not sorted")
			}
		}
	})
}
