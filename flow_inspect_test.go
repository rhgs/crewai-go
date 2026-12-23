package crewai

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactFlowCheckpoint(t *testing.T) {
	key := "sk-proj-abcdefghijklmnopqrstuvwxyz0123456789"
	long := strings.Repeat("word ", 100) // longer than redactString's cap
	cp := FlowCheckpoint{
		RunID:    "r1",
		Seq:      2,
		Status:   FlowPaused,
		State:    json.RawMessage(`{"token":"` + key + `","n":1.50,"list":["Bearer abc.def",{"url":"https://x/?api_key=secret123"}],"text":"` + long + `","<b>":true}`),
		Steps:    []FlowStepStatus{{Name: "a", Status: "failed"}},
		Errors:   map[string]string{"a": "call failed: " + key},
		Traces:   []FlowStepTrace{{Name: "a", Err: "boom " + key}},
		Pauses:   []FlowPause{{Step: "a", Key: "k", Reason: "use " + key, Detail: "input " + key}},
		Feedback: []FlowFeedback{{Key: "k", Approved: true, Reason: "ok " + key, Text: "note " + key}},
	}
	orig := cp.clone()
	got, err := RedactFlowCheckpoint(cp)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(got)
	if strings.Contains(string(all), key) || strings.Contains(string(all), "secret123") || strings.Contains(string(all), "abc.def") {
		t.Fatalf("secret kept: %s", all)
	}
	for _, want := range []string{`"n":1.50`, `"<b>":true`, "sk-p…[REDACTED]…6789", `"text":"` + long + `"`} {
		if !strings.Contains(string(got.State), want) {
			t.Fatalf("state %s lacks %s", got.State, want)
		}
	}
	if got.Pauses[0].Key != "k" || got.Steps[0].Name != "a" || got.Status != FlowPaused || got.RunID != "r1" {
		t.Fatalf("names changed: %+v", got)
	}
	if b, _ := json.Marshal(cp); string(b) != func() string { b, _ := json.Marshal(orig); return string(b) }() {
		t.Fatal("RedactFlowCheckpoint changed its input")
	}

	if _, err := RedactFlowCheckpoint(FlowCheckpoint{State: json.RawMessage(`{`)}); err == nil {
		t.Fatal("invalid state accepted")
	}
	deep := strings.Repeat("[", MaxFlowStateDepth+1) + strings.Repeat("]", MaxFlowStateDepth+1)
	if _, err := RedactFlowCheckpoint(FlowCheckpoint{State: json.RawMessage(deep)}); err == nil {
		t.Fatal("deep state accepted")
	}
	if got, err := RedactFlowCheckpoint(FlowCheckpoint{RunID: "x"}); err != nil || got.State != nil {
		t.Fatalf("empty state: %v %s", err, got.State)
	}
}
