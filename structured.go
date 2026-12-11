package crewai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

// StructuredOutput configures a Task to require JSON output validated
// against a JSON Schema. When non-nil on a Task, the executor instructs
// the model to reply with JSON only, validates the response in Go, and
// retries (repairs) up to RepairMax times if validation fails.
//
// When ToolCall is true, the executor instead declares a synthetic
// tool named "emit_result" with parameters equal to Schema, asks the
// model to call it once, and parses the tool call arguments as the
// final JSON output. This is the reliable path for providers that do
// not support structured outputs via the `format` parameter (notably
// Ollama Cloud); native tool calling is widely supported and the
// arguments are returned pre-parsed by every provider in this repo.
type StructuredOutput struct {
	// Schema is the JSON Schema the output must satisfy. Required.
	// It is stored as raw JSON so the caller can pass any schema object
	// marshaled with encoding/json.
	Schema json.RawMessage

	// RepairMax is the maximum number of repair attempts after the
	// initial call. If <= 0, it defaults to 2.
	RepairMax int

	// ToolCall switches the extraction strategy from JSON-only text
	// prompts to a synthetic emit_result tool call. Requires the
	// agent's LLM to implement ToolCallingLLM; otherwise
	// ErrToolCallStructuredUnsupported is returned.
	ToolCall bool

	// AllowTools, when true, runs a bounded tool loop (ReAct or native
	// per Agent.ToolMode) BEFORE the structured capture phase. Tool
	// transcript and facts feed the capture prompt. Default false
	// preserves the historical short-circuit that skips tools.
	AllowTools bool

	// StrictSchema, when true, makes NewStructuredOutput fail if the
	// schema contains unsupported keywords ($ref, if/then/else, format,
	// etc.). Default false: unknown keywords are ignored at validate time.
	StrictSchema bool
}

// NewStructuredOutput creates a StructuredOutput from a schema (any value
// marshalable by encoding/json) and optional functional options.
func NewStructuredOutput(schema any, opts ...func(*StructuredOutput)) (*StructuredOutput, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("crewai: marshaling schema: %w", err)
	}
	s := &StructuredOutput{Schema: raw}
	for _, opt := range opts {
		opt(s)
	}
	if s.StrictSchema {
		if err := checkSchemaSupported(raw); err != nil {
			return nil, fmt.Errorf("crewai: %w", err)
		}
	}
	return s, nil
}

// WithRepairMax sets the repair attempt limit on a StructuredOutput.
func WithRepairMax(n int) func(*StructuredOutput) {
	return func(s *StructuredOutput) { s.RepairMax = n }
}

// WithToolCall enables the emit_result tool-call extraction strategy.
// Equivalent to setting StructuredOutput.ToolCall = true. Default is
// false (backward compatible JSON-only mode).
func WithToolCall() func(*StructuredOutput) {
	return func(s *StructuredOutput) { s.ToolCall = true }
}

// WithAllowTools enables a gather phase that may invoke the agent's
// tools before structured JSON capture. Equivalent to setting
// StructuredOutput.AllowTools = true.
func WithAllowTools() func(*StructuredOutput) {
	return func(s *StructuredOutput) { s.AllowTools = true }
}

// WithStrictSchema rejects schemas that contain unsupported keywords
// at NewStructuredOutput time. Equivalent to StrictSchema = true.
func WithStrictSchema() func(*StructuredOutput) {
	return func(s *StructuredOutput) { s.StrictSchema = true }
}

// emitResultToolName is the fixed name of the synthetic tool used
// when ToolCall is enabled. The tool exists ONLY in the
// ToolSpec passed to the model; the executor never invokes it as a
// real crewai.Tool.
const emitResultToolName = "emit_result"

// defaultRepairMax is the repair limit used when RepairMax <= 0.
const defaultRepairMax = 2

// executeStructured runs the structured-output loop for a task whose
// Structured field is non-nil. It validates the output against the
// JSON Schema, and retries up to RepairMax times if validation
// fails. Two extraction strategies are supported:
//
//  1. JSON-only (default): instructs the model to reply with JSON
//     text via LLM.Call.
//  2. Tool-call (ToolCall == true): declares a synthetic tool named
//     "emit_result" with parameters = Schema and parses the model's
//     call arguments as the output. Requires the LLM to implement
//     ToolCallingLLM; returns ErrToolCallStructuredUnsupported
//     otherwise.
//
// It returns the canonicalized JSON string on success or a sentinel
// error on failure.
func executeStructured(ctx context.Context, a *Agent, t *Task, contextText string, log *slog.Logger) (string, []Fact, error) {
	if a.LLM == nil {
		return "", nil, ErrNoLLM
	}

	repairMax := t.Structured.RepairMax
	if repairMax <= 0 {
		repairMax = defaultRepairMax
	}

	schema := t.Structured.Schema
	if len(schema) == 0 {
		return "", nil, fmt.Errorf("%w: empty schema", ErrInvalidOutput)
	}

	// Pre-validate the schema itself; programmer error if invalid.
	var probe any
	if err := json.Unmarshal(schema, &probe); err != nil {
		return "", nil, fmt.Errorf("%w: invalid schema JSON: %v", ErrInvalidOutput, err)
	}

	var facts []Fact
	captureCtx := contextText
	if t.Structured.AllowTools {
		transcript, f, exhausted, err := gatherForStructured(ctx, a, t, contextText, log)
		if err != nil {
			return "", f, err
		}
		facts = f
		if transcript != "" {
			if captureCtx != "" {
				captureCtx = captureCtx + "\n\n" + transcript
			} else {
				captureCtx = transcript
			}
		}
		if exhausted {
			// D6: proceed to capture but surface a non-fatal warning.
			t.AddWarning("gather budget exhausted")
			log.DebugContext(ctx, "structured gather budget exhausted", "agent", a.Role)
		}
	}

	if t.Structured.ToolCall {
		out, err := executeStructuredToolCall(ctx, a, t, captureCtx, schema, repairMax, log)
		return out, facts, err
	}
	out, err := executeStructuredJSON(ctx, a, t, captureCtx, schema, repairMax, log)
	return out, facts, err
}

// gatherForStructured runs a tool-enabled loop without requiring the final
// answer to be JSON. It returns a compact transcript for the capture phase,
// facts from FactSource tools, whether the iteration budget was exhausted
// without a clean stop, and a hard error (LLM/ctx failures).
//
// Stop conditions (clean): model emits Final Answer (ReAct), model returns
// content without tool_calls (native), or the model produces non-protocol
// text treated as final (ReAct fallback). Exhaustion sets exhausted=true
// and still returns whatever transcript/facts were collected.
func gatherForStructured(ctx context.Context, a *Agent, t *Task, contextText string, log *slog.Logger) (transcript string, facts []Fact, exhausted bool, err error) {
	tools := effectiveTools(a, t)
	if len(tools) == 0 {
		// Nothing to gather; capture proceeds with original context.
		return "", nil, false, nil
	}

	if a.ToolMode == ToolModeNative {
		return gatherNative(ctx, a, t, contextText, tools, log)
	}
	return gatherReact(ctx, a, t, contextText, tools, log)
}

func gatherReact(ctx context.Context, a *Agent, t *Task, contextText string, tools []Tool, log *slog.Logger) (string, []Fact, bool, error) {
	maxIter := a.MaxIterations
	if maxIter <= 0 {
		maxIter = defaultMaxIterations
	}
	system := buildSystemPrompt(a) + buildToolInstructions(tools)
	// Nudge: gather info then Final Answer with a brief summary (not JSON).
	system += "\n\nYou are in a research/gather phase. Use tools as needed, then finish with Final Answer: containing a brief summary of findings (plain text, not JSON)."
	messages := []Message{
		SystemMessage(system),
		UserMessage(buildTaskPrompt(t, contextText)),
	}
	var (
		facts []Fact
		steps []string
	)
	specs := toToolSpecs(tools)
	for i := 0; i < maxIter; i++ {
		select {
		case <-ctx.Done():
			return strings.Join(steps, "\n"), facts, false, ctx.Err()
		default:
		}
		out, offered, err := modelCallReAct(ctx, a, t, PurposeGather, i, messages, specs)
		if err != nil {
			return strings.Join(steps, "\n"), facts, false, fmt.Errorf("agent %q gather: %w", a.Role, err)
		}
		out = strings.TrimSpace(out)
		if answer, ok := parseFinalAnswer(out); ok {
			steps = append(steps, "Gather summary: "+strings.TrimSpace(answer))
			return strings.Join(steps, "\n"), facts, false, nil
		}
		action, input, ok := parseAction(out)
		if !ok {
			// Non-protocol text: treat as summary and stop cleanly.
			steps = append(steps, "Gather summary: "+out)
			return strings.Join(steps, "\n"), facts, false, nil
		}
		messages = append(messages, AssistantMessage(out))
		tool, found := offeredTool(tools, offered, action)
		var observation string
		if !found {
			observation = fmt.Sprintf("Error: tool %q does not exist.", action)
		} else {
			log.InfoContext(ctx, "tool invoked", "agent", a.Role, "tool", action, "phase", "gather")
			run := invokeTool(ctx, a, t, tool, ToolInvocation{Tool: action, Input: input, Iteration: i})
			if run.Abort != nil {
				return strings.Join(steps, "\n"), facts, false, fmt.Errorf("agent %q gather: tool %q: %w", a.Role, action, run.Abort)
			}
			observation = run.Output
			facts = dedupFacts(facts, run.Facts)
			steps = append(steps, fmt.Sprintf("Tool %s => %s", action, truncateForGather(observation)))
		}
		messages = append(messages, UserMessage("Observation: "+observation))
	}
	// Budget exhausted — D6 caller adds warning.
	return strings.Join(steps, "\n"), facts, true, nil
}

func gatherNative(ctx context.Context, a *Agent, t *Task, contextText string, tools []Tool, log *slog.Logger) (string, []Fact, bool, error) {
	if _, ok := a.LLM.(ToolCallingLLM); !ok {
		return "", nil, false, ErrNativeToolsUnsupported
	}
	maxIter := a.MaxIterations
	if maxIter <= 0 {
		maxIter = defaultMaxIterations
	}
	specs := toToolSpecs(tools)
	system := buildSystemPrompt(a) + "\n\nYou are in a research/gather phase. Call tools as needed, then respond with a brief plain-text summary and no further tool calls."
	messages := []Message{
		SystemMessage(system),
		UserMessage(buildTaskPrompt(t, contextText)),
	}
	var (
		facts []Fact
		steps []string
	)
	for i := 0; i < maxIter; i++ {
		select {
		case <-ctx.Done():
			return strings.Join(steps, "\n"), facts, false, ctx.Err()
		default:
		}
		resp, offered, err := modelCallWithTools(ctx, a, t, PurposeGather, i, messages, specs)
		if err != nil {
			return strings.Join(steps, "\n"), facts, false, fmt.Errorf("agent %q gather: %w", a.Role, err)
		}
		if len(resp.ToolCalls) == 0 {
			sum := strings.TrimSpace(resp.Content)
			if sum != "" {
				steps = append(steps, "Gather summary: "+sum)
			}
			return strings.Join(steps, "\n"), facts, false, nil
		}
		messages = append(messages, Message{Role: RoleAssistant, Content: resp.Content, ToolCalls: resp.ToolCalls})
		for _, tc := range resp.ToolCalls {
			name := tc.Function.Name
			tool, found := offeredTool(tools, offered, name)
			var observation string
			if !found {
				observation = fmt.Sprintf("Error: tool %q does not exist.", name)
			} else if err := validateToolArgs(tc.Function.Arguments); err != nil {
				// Same check as the native tool loop: bad model arguments
				// never reach the hooks or the tool.
				observation = fmt.Sprintf("Error: %v", err)
			} else {
				args := string(tc.Function.Arguments)
				log.InfoContext(ctx, "tool invoked", "agent", a.Role, "tool", name, "phase", "gather")
				run := invokeTool(ctx, a, t, tool, ToolInvocation{Tool: name, CallID: tc.ID, Native: true, Iteration: i, Input: args})
				if run.Abort != nil {
					return strings.Join(steps, "\n"), facts, false, fmt.Errorf("agent %q gather: tool %q: %w", a.Role, name, run.Abort)
				}
				observation = run.Output
				facts = dedupFacts(facts, run.Facts)
				steps = append(steps, fmt.Sprintf("Tool %s => %s", name, truncateForGather(observation)))
			}
			messages = append(messages, Message{
				Role:       RoleTool,
				Content:    observation,
				ToolName:   name,
				ToolCallID: tc.ID,
			})
		}
	}
	return strings.Join(steps, "\n"), facts, true, nil
}

// truncateForGather keeps gather transcript steps bounded.
func truncateForGather(s string) string {
	const max = 512
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// executeStructuredJSON is the legacy path: instructions ask the
// model to reply with JSON only.
func executeStructuredJSON(ctx context.Context, a *Agent, t *Task, contextText string, schema json.RawMessage, repairMax int, log *slog.Logger) (string, error) {
	system := buildSystemPrompt(a) + "\n\n" + structuredSystemInstruction
	taskPrompt := buildStructuredPrompt(t, contextText, schema)

	messages := []Message{
		SystemMessage(system),
		UserMessage(taskPrompt),
	}

	attempt := 0
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}

		out, err := modelCall(ctx, a, t, PurposeStructured, attempt, messages)
		if err != nil {
			return "", fmt.Errorf("agent %q: %w", a.Role, err)
		}

		cleaned := extractJSON(out)
		canonical, valErr := validateAndCanonicalize(cleaned, schema)
		if valErr == nil {
			log.DebugContext(ctx, "structured output validated", "agent", a.Role, "attempt", attempt)
			return canonical, nil
		}

		log.DebugContext(ctx, "structured output validation failed", "agent", a.Role, "attempt", attempt, "error", valErr)
		emitEvent(ctx, CrewEvent{
			Type:      EventStructuredRepair,
			Task:      taskLabel(t, 0),
			Agent:     a.Role,
			Iteration: attempt,
			Attrs:     map[string]any{"reason": "validation_failed"},
		})

		if attempt >= repairMax {
			return "", fmt.Errorf("agent %q: %w (last error: %v)", a.Role, ErrRepairBudgetExceeded, valErr)
		}

		messages = append(messages,
			AssistantMessage(out),
			UserMessage(buildRepairPrompt(out, valErr, schema)),
		)
		attempt++
	}
}

// executeStructuredToolCall is the emit_result tool-call extraction
// strategy. The synthetic tool emit_result carries the JSON Schema as
// its parameters; the model is asked to call it exactly once. The
// tool's arguments — already RawMessage-normalised by every
// ToolCallingLLM implementation in this repo (llm/openai.go,
// llm/ollama.go, etc.) — are the canonical output.
//
// If the model fails to call the tool (returns plain text instead),
// the loop falls into a repair cycle with a prompt asking it to call
// the tool. After RepairMax failed attempts, returns
// ErrRepairBudgetExceeded.
func executeStructuredToolCall(ctx context.Context, a *Agent, t *Task, contextText string, schema json.RawMessage, repairMax int, log *slog.Logger) (string, error) {
	if _, ok := a.LLM.(ToolCallingLLM); !ok {
		return "", ErrToolCallStructuredUnsupported
	}

	spec := ToolSpec{
		Type: "function",
		Function: ToolFunction{
			Name:        emitResultToolName,
			Description: "Submit the structured answer to the task. Call this tool exactly once.",
			Parameters:  schema,
		},
	}

	system := buildSystemPrompt(a) + "\n\n" + toolCallStructuredInstruction
	taskPrompt := buildStructuredPrompt(t, contextText, schema)

	messages := []Message{
		SystemMessage(system),
		UserMessage(taskPrompt),
	}

	attempt := 0
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}

		resp, offered, err := modelCallWithTools(ctx, a, t, PurposeStructured, attempt, messages, []ToolSpec{spec})
		if err != nil {
			return "", fmt.Errorf("agent %q: %w", a.Role, err)
		}
		if !slices.ContainsFunc(offered, func(s ToolSpec) bool { return s.Function.Name == spec.Function.Name }) {
			// A hook removed the capture tool: nothing may be captured.
			return "", fmt.Errorf("agent %q: %w", a.Role, &BlockedError{
				Reason: "the " + spec.Function.Name + " tool was removed by a hook",
				Source: "tools-filter",
			})
		}

		canonical, valErr, found := extractEmitResultArguments(resp.ToolCalls, schema)
		if found && valErr == nil {
			log.DebugContext(ctx, "structured output validated (tool-call)", "agent", a.Role, "attempt", attempt)
			return canonical, nil
		}

		log.DebugContext(ctx, "structured output validation failed (tool-call)", "agent", a.Role, "attempt", attempt, "error", valErr)
		emitEvent(ctx, CrewEvent{
			Type:      EventStructuredRepair,
			Task:      taskLabel(t, 0),
			Agent:     a.Role,
			Iteration: attempt,
			Attrs:     map[string]any{"reason": "validation_failed", "mode": "tool_call"},
		})

		if attempt >= repairMax {
			return "", fmt.Errorf("agent %q: %w (last error: %v)", a.Role, ErrRepairBudgetExceeded, valErr)
		}

		// Compose an assistant entry that mirrors what the model
		// returned, so subsequent turns carry context.
		assistantMsg := Message{
			Role:      RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		}
		messages = append(messages, assistantMsg)

		// Feedback goes into the next user turn so the model can
		// retry: "you did not call emit_result" or "your arguments
		// failed validation".
		feedback := "Your previous reply did not satisfy the required schema."
		if resp.Content != "" && len(resp.ToolCalls) == 0 {
			feedback = "Your previous reply was plain text. Call the emit_result tool exactly once with your answer as arguments."
		} else if valErr != nil {
			feedback = "Your emit_result call did not validate: " + valErr.Error()
		}
		messages = append(messages, UserMessage(buildToolCallRepairPrompt(feedback, schema)))
		attempt++
	}
}

// extractEmitResultArguments finds the emit_result tool call (if any)
// in the response, validates it against schema, and returns the
// canonical JSON. found=false means the model did not call the
// tool; the caller treats it as a failed validation that can be
// repaired.
func extractEmitResultArguments(calls []ToolCall, schema json.RawMessage) (canonical string, valErr error, found bool) {
	for _, tc := range calls {
		if tc.Function.Name != emitResultToolName {
			continue
		}
		found = true
		args := tc.Function.Arguments
		if len(args) == 0 {
			valErr = fmt.Errorf("%w: emit_result arguments are empty", ErrInvalidOutput)
			return
		}
		canonical, valErr = validateAndCanonicalize(string(args), schema)
		return
	}
	return
}

// validateAndCanonicalize validates cleaned JSON text against the schema
// and, on success, returns the canonicalized (re-marshaled) JSON string.
// On failure it returns an empty string and a non-nil error wrapping
// ErrInvalidOutput.
func validateAndCanonicalize(cleaned string, schema json.RawMessage) (string, error) {
	// Syntax check: unmarshal into a json.RawMessage to confirm valid JSON.
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(cleaned), &raw); err != nil {
		return "", fmt.Errorf("%w: invalid JSON: %v", ErrInvalidOutput, err)
	}

	if valErr := validateSchema(raw, schema); valErr != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidOutput, valErr)
	}

	// Canonicalize: re-marshal for a stable, compact representation.
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("%w: canonicalization: %v", ErrInvalidOutput, err)
	}
	canonical, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("%w: canonicalization: %v", ErrInvalidOutput, err)
	}
	return string(canonical), nil
}

// extractJSON extracts the JSON payload from a model response. It trims
// leading/trailing whitespace and strips optional markdown code fences
// (```json ... ```). It does NOT attempt to find JSON inside arbitrary
// free text; if the result is not valid JSON, the validator will report
// an error and the repair loop handles it.
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	// Strip opening fence.
	if strings.HasPrefix(s, "```") {
		// Remove the opening fence line.
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			return s
		}
		s = strings.TrimSpace(s[idx+1:])
	}
	// Strip closing fence.
	if strings.HasSuffix(s, "```") {
		s = strings.TrimSpace(s[:len(s)-3])
	}
	return strings.TrimSpace(s)
}
