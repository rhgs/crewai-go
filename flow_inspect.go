package crewai

import "fmt"

// RedactFlowCheckpoint returns a copy of cp with token-like text masked
// (D-I8): API keys and other long alphanumeric tokens, bearer tokens and
// secret query parameters, the same patterns RedactHandler masks in logs.
// It masks every string value in State (object keys are kept), the step
// errors, trace errors, and the reason and detail of pauses and feedback.
// Names, keys, numbers and statuses are left as they are.
//
// Redaction is best-effort, not a confidentiality boundary: a secret that
// does not look like a token is kept. It fails only when State is not
// valid JSON or is nested deeper than MaxFlowStateDepth.
func RedactFlowCheckpoint(cp FlowCheckpoint) (FlowCheckpoint, error) {
	cp = cp.clone()
	if len(cp.State) > 0 {
		v, err := decodeFlowState(cp.State)
		if err != nil {
			return FlowCheckpoint{}, fmt.Errorf("redact state: %w", err)
		}
		cp.State = compactFlowValue(redactFlowValue(v))
	}
	for k, e := range cp.Errors {
		cp.Errors[k] = redactSecrets(e)
	}
	for i := range cp.Traces {
		cp.Traces[i].Err = redactSecrets(cp.Traces[i].Err)
	}
	for i := range cp.Pauses {
		cp.Pauses[i].Reason = redactSecrets(cp.Pauses[i].Reason)
		cp.Pauses[i].Detail = redactSecrets(cp.Pauses[i].Detail)
	}
	for i := range cp.Feedback {
		cp.Feedback[i].Reason = redactSecrets(cp.Feedback[i].Reason)
		cp.Feedback[i].Text = redactSecrets(cp.Feedback[i].Text)
	}
	return cp, nil
}

// redactFlowValue masks the string values of a decoded JSON value in
// place and returns it.
func redactFlowValue(v any) any {
	switch t := v.(type) {
	case string:
		return redactSecrets(t)
	case map[string]any:
		for k, x := range t {
			t[k] = redactFlowValue(x)
		}
	case []any:
		for i, x := range t {
			t[i] = redactFlowValue(x)
		}
	}
	return v
}
