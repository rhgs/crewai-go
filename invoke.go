package crewai

import (
	"context"
	"fmt"
	"time"
)

// Call purposes (Plan/PLAN.hooks.md D-H7). Every model call the core makes
// goes through modelCall, modelCallText or modelCallWithTools with one of
// these, and the purpose is reported as the "purpose" attribute of the
// llm_call_* events.
const (
	purposeReact      = "react"      // ReAct loop turn (text tools)
	purposeAnswer     = "answer"     // no-tools answer (streaming-aware)
	purposeTools      = "tools"      // native tool-calling loop turn
	purposeGather     = "gather"     // structured output: tool gather phase
	purposeStructured = "structured" // structured output: JSON capture / repair
	purposePlan       = "plan"       // agentic loop: plan
	purposeEvaluate   = "evaluate"   // agentic loop: evaluation (and its repair)
	purposeRewrite    = "rewrite"    // agentic loop: rewrite-only refinement
	purposeManager    = "manager"    // hierarchical manager choosing an agent
)

// modelCall is the single choke point for plain LLM.Call requests made by
// the core (D-H11). It emits llm_call_started / llm_call_completed with the
// call's token usage.
func modelCall(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, messages []Message) (string, error) {
	var out string
	err := withModelCallEvents(ctx, a, t, purpose, iteration, func(ctx context.Context, llm LLM) error {
		var err error
		out, err = llm.Call(ctx, messages)
		return err
	})
	return out, err
}

// modelCallText is modelCall for final-answer paths that may stream: when a
// StreamFunc is on ctx and the LLM implements StreamingLLM, deltas go to the
// sink (D-S4). Use only on the streaming path matrix "Yes" sites.
func modelCallText(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, messages []Message) (string, error) {
	var out string
	err := withModelCallEvents(ctx, a, t, purpose, iteration, func(ctx context.Context, llm LLM) error {
		var err error
		out, err = callLLMText(ctx, llm, messages, t, a)
		return err
	})
	return out, err
}

// modelCallWithTools is the choke point for native tool-calling requests.
// The caller has already checked that a.LLM implements ToolCallingLLM.
func modelCallWithTools(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, messages []Message, specs []ToolSpec) (*ToolCallResponse, error) {
	var resp *ToolCallResponse
	err := withModelCallEvents(ctx, a, t, purpose, iteration, func(ctx context.Context, llm LLM) error {
		tcll, ok := llm.(ToolCallingLLM)
		if !ok {
			return ErrNativeToolsUnsupported
		}
		var err error
		resp, err = tcll.CallWithTools(ctx, messages, specs)
		if err == nil && resp == nil {
			err = fmt.Errorf("crewai: %s returned a nil response", llm.Model())
		}
		return err
	})
	return resp, err
}

// withModelCallEvents runs call with a per-call usage collector and wraps it
// in llm_call_* events (D-C3/D-C9, D-U5).
func withModelCallEvents(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, call func(context.Context, LLM) error) error {
	taskName := ""
	if t != nil {
		taskName = taskLabel(t, 0)
	}
	agentRole := ""
	var llm LLM
	if a != nil {
		agentRole = a.Role
		llm = a.LLM
	}
	attrs := map[string]any{"purpose": purpose}
	if llm != nil {
		if model := llm.Model(); model != "" {
			attrs["model"] = model
		}
	}
	emitEvent(ctx, CrewEvent{
		Type:      EventLLMCallStarted,
		Task:      taskName,
		Agent:     agentRole,
		Iteration: iteration,
		Attrs:     attrs,
	})
	start := time.Now()
	var err error
	if llm == nil {
		err = ErrNoLLM
	} else {
		callUsage := &UsageCollector{}
		err = call(ContextWithUsage(ctx, callUsage), llm)
		usageAttrs(attrs, callUsage.Total())
	}
	ev := CrewEvent{
		Type:       EventLLMCallCompleted,
		Task:       taskName,
		Agent:      agentRole,
		Iteration:  iteration,
		DurationMs: time.Since(start).Milliseconds(),
		Attrs:      attrs,
	}
	if err != nil {
		emitEventErr(ctx, ev, err)
		return err
	}
	emitEvent(ctx, ev)
	return nil
}

// toolRun is the outcome of one tool invocation through invokeTool.
type toolRun struct {
	// Output is what the model will see: the truncated result, or the
	// "Error running tool" text when the tool failed.
	Output   string
	Failed   bool
	Duration time.Duration
	// Facts are the FactSource facts after a successful call (nil otherwise).
	Facts []Fact
}

// invokeTool is the single choke point for running a tool the model asked
// for (D-H11). Callers resolve the tool (unknown names never get here), log,
// and emit progress; invokeTool runs it, bounds the output and collects
// facts.
func invokeTool(ctx context.Context, tool Tool, name, input string) toolRun {
	start := time.Now()
	result, err := tool.Call(ctx, input)
	run := toolRun{Duration: time.Since(start)}
	if err != nil {
		run.Failed = true
		run.Output = fmt.Sprintf("Error running tool %q: %v", name, err)
		return run
	}
	run.Output = truncateToolOutput(result)
	if fs, ok := tool.(FactSource); ok {
		run.Facts = fs.Facts()
	}
	return run
}
