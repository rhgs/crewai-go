package crewai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// modelCall is the single choke point for plain LLM.Call requests made by
// the core (D-H11). It runs the model hooks and emits llm_call_started /
// llm_call_completed with the call's token usage.
func modelCall(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, messages []Message) (string, error) {
	c, err := hookedModelCall(ctx, a, t, purpose, iteration, messages, nil, func(ctx context.Context, llm LLM, c *ModelCall) error {
		var err error
		c.Response, err = llm.Call(ctx, c.Messages)
		return err
	})
	if err != nil {
		return "", err
	}
	return c.Response, nil
}

// modelCallText is modelCall for final-answer paths that may stream: when a
// StreamFunc is on ctx and the LLM implements StreamingLLM, deltas go to the
// sink (D-S4). Use only on the streaming path matrix "Yes" sites. After
// hooks see the assembled text; deltas already streamed are not recalled
// (D-H12).
func modelCallText(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, messages []Message) (string, error) {
	c, err := hookedModelCall(ctx, a, t, purpose, iteration, messages, nil, func(ctx context.Context, llm LLM, c *ModelCall) error {
		var err error
		c.Response, err = callLLMText(ctx, llm, c.Messages, t, a)
		return err
	})
	if err != nil {
		return "", err
	}
	return c.Response, nil
}

// modelCallWithTools is the choke point for native tool-calling requests.
// The caller has already checked that a.LLM implements ToolCallingLLM. It
// also returns the specs actually sent: a before hook may have filtered
// them, and callers resolve tool calls with offeredTool so a filtered tool
// cannot run even if the model names it.
func modelCallWithTools(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, messages []Message, specs []ToolSpec) (*ToolCallResponse, []ToolSpec, error) {
	c, err := hookedModelCall(ctx, a, t, purpose, iteration, messages, specs, func(ctx context.Context, llm LLM, c *ModelCall) error {
		tcll, ok := llm.(ToolCallingLLM)
		if !ok {
			return ErrNativeToolsUnsupported
		}
		var err error
		c.ToolResponse, err = tcll.CallWithTools(ctx, c.Messages, c.Tools)
		if err == nil && c.ToolResponse == nil {
			err = fmt.Errorf("crewai: %s returned a nil response", llm.Model())
		}
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if c.ToolResponse == nil { // an after hook dropped it
		return nil, nil, fmt.Errorf("crewai: after_model_call hook left a nil response")
	}
	return c.ToolResponse, c.Tools, nil
}

// offeredTool resolves a native tool call against the tools whose specs
// were sent on this turn (see modelCallWithTools).
func offeredTool(tools []Tool, offered []ToolSpec, name string) (Tool, bool) {
	if !slices.ContainsFunc(offered, func(s ToolSpec) bool { return s.Function.Name == name }) {
		return nil, false
	}
	return findTool(tools, name)
}

// offeredNames lists the tool names sent on this turn.
func offeredNames(offered []ToolSpec) []string {
	names := make([]string, len(offered))
	for i, s := range offered {
		names[i] = s.Function.Name
	}
	return names
}

// hookedModelCall runs the before hooks, the call (wrapped in llm_call_*
// events) and the after hooks. With no hooks on ctx it is a direct call.
func hookedModelCall(ctx context.Context, a *Agent, t *Task, purpose string, iteration int, messages []Message, specs []ToolSpec, call func(context.Context, LLM, *ModelCall) error) (*ModelCall, error) {
	c := &ModelCall{Purpose: purpose, Iteration: iteration, Messages: messages, Tools: specs}
	run := func(ctx context.Context, llm LLM) error { return call(ctx, llm, c) }
	hooks := hooksFromCtx(ctx)
	if hooks == nil {
		return c, withModelCallEvents(ctx, a, t, purpose, iteration, run)
	}

	c.Agent, c.Task = callLabels(a, t)
	if a != nil && a.LLM != nil {
		c.Model = a.LLM.Model()
	}
	// Hooks edit copies: the caller's conversation is untouched (D-H6).
	c.Messages = slices.Clone(messages)
	c.Tools = slices.Clone(specs)

	if be := runModelHooks(ctx, hooks, false, c); be != nil {
		emitHookBlocked(ctx, HookBeforeModelCall, c.Agent, c.Task, "", be)
		c.Blocked, c.Err = true, be
		runModelHooks(ctx, hooks, true, c) // observe only: already blocked
		return c, be
	}
	err := withModelCallEvents(ctx, a, t, purpose, iteration, run)
	if err != nil {
		c.Response, c.ToolResponse = "", nil
	}
	c.Err = err
	if be := runModelHooks(ctx, hooks, true, c); be != nil {
		emitHookBlocked(ctx, HookAfterModelCall, c.Agent, c.Task, "", be)
		return c, be
	}
	return c, err
}

// callLabels returns the agent role and task label used by hooks and events.
func callLabels(a *Agent, t *Task) (agent, task string) {
	if a != nil {
		agent = a.Role
	}
	if t != nil {
		task = taskLabel(t, 0)
	}
	return agent, task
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
	// Output is what the model will see: the truncated result, the
	// "Error running tool" text, or the block message.
	Output   string
	Failed   bool
	Blocked  bool
	Duration time.Duration
	// Facts are the FactSource facts after a successful, unblocked call.
	Facts []Fact
}

// invokeTool is the single choke point for running a tool the model asked
// for (D-H11). Callers resolve the tool (unknown names never get here) and
// fill inv's Tool, Input, CallID, Native and Iteration; they log and emit
// progress. invokeTool runs the tool hooks and the tool, bounds the output
// and collects facts.
func invokeTool(ctx context.Context, a *Agent, t *Task, tool Tool, inv ToolInvocation) toolRun {
	start := time.Now()
	hooks := hooksFromCtx(ctx)
	if hooks == nil {
		run := checkAndCallTool(ctx, tool, &inv)
		run.Duration = time.Since(start)
		return run
	}

	inv.Agent, inv.Task = callLabels(a, t)
	var run toolRun
	if be := runToolHooks(ctx, hooks, false, &inv); be != nil {
		emitHookBlocked(ctx, HookBeforeToolCall, inv.Agent, inv.Task, inv.Tool, be)
		inv.Blocked, inv.Err = true, be
		inv.Output = blockedObservation(inv.Tool, be)
		run.Blocked = true
	} else {
		run = checkAndCallTool(ctx, tool, &inv)
	}
	if be := runToolHooks(ctx, hooks, true, &inv); be != nil {
		emitHookBlocked(ctx, HookAfterToolCall, inv.Agent, inv.Task, inv.Tool, be)
		inv.Output = blockedObservation(inv.Tool, be)
		run.Blocked, run.Failed, run.Facts = true, false, nil
	}
	run.Output = truncateToolOutput(inv.Output)
	run.Duration = time.Since(start)
	return run
}

// checkAndCallTool checks native JSON arguments (MaxToolArgsBytes /
// MaxToolArgsDepth) on every native path, after any hook edit (§6), then
// runs the tool and records its result in inv.
func checkAndCallTool(ctx context.Context, tool Tool, inv *ToolInvocation) toolRun {
	var run toolRun
	if inv.Native {
		if err := validateToolArgs(json.RawMessage(inv.Input)); err != nil {
			inv.Err = err
			inv.Output = fmt.Sprintf("Error: %v", err)
			run.Failed = true
			run.Output = inv.Output
			return run
		}
	}
	result, err := tool.Call(ctx, inv.Input)
	if err != nil {
		inv.Err = err
		inv.Output = fmt.Sprintf("Error running tool %q: %v", inv.Tool, err)
		run.Failed = true
		run.Output = inv.Output
		return run
	}
	inv.Output = truncateToolOutput(result)
	run.Output = inv.Output
	if fs, ok := tool.(FactSource); ok {
		run.Facts = fs.Facts()
	}
	return run
}
