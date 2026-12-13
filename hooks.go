package crewai

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Call purposes reported in ModelCall.Purpose and in the "purpose"
// attribute of the llm_call_* events (Plan/PLAN.hooks.md D-H7). Hooks use
// them to skip calls they do not care about, such as evaluator or manager
// calls.
const (
	PurposeReact      = "react"      // ReAct loop turn (text tools)
	PurposeAnswer     = "answer"     // no-tools answer (streaming-aware)
	PurposeTools      = "tools"      // native tool-calling loop turn
	PurposeGather     = "gather"     // structured output: tool gather phase
	PurposeStructured = "structured" // structured output: JSON capture / repair
	PurposePlan       = "plan"       // agentic loop: plan
	PurposeEvaluate   = "evaluate"   // agentic loop: evaluation (and its repair)
	PurposeRewrite    = "rewrite"    // agentic loop: rewrite-only refinement
	PurposeManager    = "manager"    // hierarchical manager choosing an agent
)

// Hook points, reported in the "point" attribute of hook_blocked events.
const (
	HookBeforeModelCall = "before_model_call"
	HookAfterModelCall  = "after_model_call"
	HookBeforeToolCall  = "before_tool_call"
	HookAfterToolCall   = "after_tool_call"
)

// ModelCall describes one LLM request made by the core. Before hooks may
// edit Messages and Tools; after hooks may edit Response or ToolResponse.
type ModelCall struct {
	Agent     string // agent role ("" when the call has no agent)
	Task      string // task label ("" outside a task)
	Model     string // LLM.Model()
	Purpose   string // one of the Purpose* constants
	Iteration int    // loop iteration, refinement round or repair attempt; 0 when none
	// DelegatedBy lists the roles that delegated to Agent through
	// delegate_to_coworker, outermost first; nil outside delegation.
	DelegatedBy []string

	// Agent, Task, Model, Purpose, Iteration and DelegatedBy describe the
	// call; edits to them are discarded after each hook.

	// Messages is a copy of the request's message slice: edits apply to
	// this call only and never leak into the agent's conversation (D-H6).
	// The Message values are copied shallowly; replace a message instead
	// of mutating its ToolCalls in place.
	Messages []Message
	// Tools are the tools the model may call on this turn. On native
	// tool-calling calls they are the specs sent to the provider; on ReAct
	// turns ("react", "gather" in text mode) they describe the tools the
	// system prompt lists. Before hooks may filter them, and a removed
	// tool cannot run on this turn in either mode (the ReAct system prompt
	// still names it unless the hook also edits Messages). Nil on calls
	// that offer no tools.
	Tools []ToolSpec

	// Response is the text response (after hooks; "" for native calls).
	Response string
	// ToolResponse is the native tool-calling response (after hooks; nil
	// for text calls). Its tool calls go through the usual argument
	// checks before any tool runs.
	ToolResponse *ToolCallResponse
	// Err is the call's error, or the block error when a before hook
	// blocked it (after hooks; read-only: changing it has no effect).
	Err error
	// Blocked reports that a before hook blocked the call (after hooks).
	Blocked bool
}

// ToolInvocation describes one tool call made on behalf of the model.
// Before hooks may edit Input; after hooks may edit Output.
type ToolInvocation struct {
	Agent     string // agent role
	Task      string // task label ("" outside a task)
	Tool      string // tool name
	CallID    string // native tool-call id ("" on ReAct)
	Native    bool   // the call came from native tool calling (Input is JSON)
	Iteration int    // loop iteration of the model turn that asked for it
	// DelegatedBy lists the roles that delegated to Agent through
	// delegate_to_coworker, outermost first; nil outside delegation.
	DelegatedBy []string

	// Agent, Task, Tool, CallID, Native, Iteration and DelegatedBy
	// describe the call; edits to them are discarded after each hook.

	// Input is the ReAct "Action Input" text or the native JSON
	// arguments. An edited native Input is checked again against
	// MaxToolArgsBytes / MaxToolArgsDepth before the tool runs.
	Input string
	// Output is what the model will see (after hooks): the tool's result
	// truncated to MaxToolOutputBytes, the "Error running tool" text, or
	// the block message. An edited Output is truncated again.
	Output string
	// Facts are the FactSource facts of a successful call (after hooks).
	// After hooks may filter or edit them, for instance when they clean
	// Output; they are dropped when the call is blocked.
	Facts []Fact
	// Err is the tool's error, or the block error (after hooks; read-only).
	Err error
	// Blocked reports that a before hook blocked the call (after hooks).
	Blocked bool
}

// ModelHook intercepts a model call. Returning an error blocks the call
// (before) or fails it (after).
type ModelHook func(ctx context.Context, c *ModelCall) error

// ToolHook intercepts a tool call. Returning an error blocks the call
// (before) or withholds its result from the model (after).
type ToolHook func(ctx context.Context, t *ToolInvocation) error

// Hooks groups the four interception points (D-H1). Nil fields are
// skipped. Hooks are called on the goroutine of the call they intercept;
// Async waves and parallel stages call them concurrently, so they must be
// safe for concurrent use.
//
// Hooks are fail-closed (D-H5): any error, and any panic (recovered),
// blocks. After hooks run for every call that reached the before point,
// including failed and blocked ones (see Err and Blocked).
type Hooks struct {
	BeforeModelCall ModelHook
	AfterModelCall  ModelHook
	BeforeToolCall  ToolHook
	AfterToolCall   ToolHook
}

func (h Hooks) empty() bool {
	return h.BeforeModelCall == nil && h.AfterModelCall == nil &&
		h.BeforeToolCall == nil && h.AfterToolCall == nil
}

// ErrBlocked is matched with errors.Is by every error a hook uses to block
// a call, including plain errors and recovered panics.
var ErrBlocked = errors.New("crewai: blocked by hook")

// BlockedError is the error of a blocked call. Hooks return one with Block;
// any other error a hook returns is wrapped in one (Err holds it).
type BlockedError struct {
	// Reason is shown to the model when a tool call is blocked.
	Reason string
	// Source names the policy that blocked, for logs and events
	// ("panic" for a recovered hook panic).
	Source string
	// Err is the hook's original error when it was not a *BlockedError.
	Err error
}

// Block returns a *BlockedError: return it from a hook to block the call.
func Block(reason, source string) error {
	return &BlockedError{Reason: reason, Source: source}
}

func (e *BlockedError) Error() string {
	msg := ErrBlocked.Error()
	if e.Source != "" {
		msg += " (" + e.Source + ")"
	}
	if e.Reason != "" {
		msg += ": " + e.Reason
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

// Is reports whether target is ErrBlocked.
func (e *BlockedError) Is(target error) bool { return target == ErrBlocked }

// Unwrap returns the hook's original error, if any.
func (e *BlockedError) Unwrap() error { return e.Err }

// defaultBlockReason is what the model sees when a hook blocks with an
// error that is not a *BlockedError: the error text may hold internal
// details (hosts, stack traces), so it stays in BlockedError.Err.
const defaultBlockReason = "blocked by policy"

// asBlocked normalizes a hook error into a *BlockedError (fail-closed). A
// typed-nil *BlockedError still blocks.
func asBlocked(err error) *BlockedError {
	var be *BlockedError
	if errors.As(err, &be) {
		if be != nil {
			return be
		}
		return &BlockedError{Reason: defaultBlockReason, Source: "nil-error"}
	}
	return &BlockedError{Reason: defaultBlockReason, Err: err}
}

type hooksNode struct {
	h      Hooks
	parent *hooksNode
}

type hooksKey struct{}

// ContextWithHooks attaches h to ctx. Hooks chain: hooks attached earlier
// (outer) run before hooks attached later (inner) on before points, and
// after them on after points (D-H3). Crew.WithHooks hooks are attached at
// Kickoff, inside any hooks already on ctx. Empty Hooks return ctx.
func ContextWithHooks(ctx context.Context, h Hooks) context.Context {
	if h.empty() {
		return ctx
	}
	parent, _ := ctx.Value(hooksKey{}).(*hooksNode)
	return context.WithValue(ctx, hooksKey{}, &hooksNode{h: h, parent: parent})
}

// hooksFromCtx returns the hooks on ctx, outermost first; nil when none.
func hooksFromCtx(ctx context.Context) []Hooks {
	node, _ := ctx.Value(hooksKey{}).(*hooksNode)
	if node == nil {
		return nil
	}
	var out []Hooks
	for ; node != nil; node = node.parent {
		out = append(out, node.h)
	}
	slices.Reverse(out)
	return out
}

// callHook runs fn and normalizes its error, turning a panic (in the hook
// or in its error's Error method) into a block (D-H5).
func callHook(fn func() error) (be *BlockedError) {
	defer func() {
		if r := recover(); r != nil {
			be = &BlockedError{Reason: "hook panicked", Source: "panic", Err: fmt.Errorf("hook panic: %v", r)}
		}
	}()
	if err := fn(); err != nil {
		be = asBlocked(err)
		_ = be.Error() // surface a panicking Error method here, under recover
	}
	return be
}

// runModelHooks runs the before (outer→inner) or after (inner→outer) model
// hooks and returns the first error as a *BlockedError.
func runModelHooks(ctx context.Context, hooks []Hooks, after bool, c *ModelCall) *BlockedError {
	var first *BlockedError
	agent, task, model, purpose, iter, by := c.Agent, c.Task, c.Model, c.Purpose, c.Iteration, c.DelegatedBy
	restore := func() {
		c.Agent, c.Task, c.Model, c.Purpose, c.Iteration, c.DelegatedBy = agent, task, model, purpose, iter, by
	}
	for i := range hooks {
		h := hooks[i]
		fn := h.BeforeModelCall
		if after {
			h = hooks[len(hooks)-1-i]
			fn = h.AfterModelCall
		}
		if fn == nil {
			continue
		}
		be := callHook(func() error { return fn(ctx, c) })
		restore()
		if be != nil {
			if !after {
				return be
			}
			if first == nil {
				first = be
			}
		}
	}
	return first
}

// runToolHooks is runModelHooks for tool hooks.
func runToolHooks(ctx context.Context, hooks []Hooks, after bool, t *ToolInvocation) *BlockedError {
	var first *BlockedError
	agent, task, tool, id, native, iter, by := t.Agent, t.Task, t.Tool, t.CallID, t.Native, t.Iteration, t.DelegatedBy
	restore := func() {
		t.Agent, t.Task, t.Tool, t.CallID, t.Native, t.Iteration, t.DelegatedBy = agent, task, tool, id, native, iter, by
	}
	for i := range hooks {
		h := hooks[i]
		fn := h.BeforeToolCall
		if after {
			h = hooks[len(hooks)-1-i]
			fn = h.AfterToolCall
		}
		if fn == nil {
			continue
		}
		be := callHook(func() error { return fn(ctx, t) })
		restore()
		if be != nil {
			if !after {
				return be
			}
			if first == nil {
				first = be
			}
		}
	}
	return first
}

// emitHookBlocked reports a block (D-H10). The reason may quote prompts or
// tool input, so it is redacted.
func emitHookBlocked(ctx context.Context, point, agent, task, tool string, be *BlockedError) {
	attrs := map[string]any{"point": point, "reason": redactString(be.Reason)}
	if be.Source != "" {
		attrs["source"] = be.Source
	}
	if tool != "" {
		attrs["tool"] = tool
	}
	emitEventErr(ctx, CrewEvent{
		Type:  EventHookBlocked,
		Agent: agent,
		Task:  task,
		Tool:  tool,
		Attrs: attrs,
	}, be.Err)
}

// blockedObservation is what the model sees for a blocked tool call.
func blockedObservation(tool string, be *BlockedError) string {
	reason := be.Reason
	if reason == "" {
		reason = "blocked by policy"
	}
	return fmt.Sprintf("Tool %q blocked: %s", tool, reason)
}

// ForTools scopes the tool points of h to the named tools (D-H8): its
// BeforeToolCall and AfterToolCall run only for calls to these tools. The
// model points of h are returned unchanged. An empty names list matches no
// tool.
func ForTools(names []string, h Hooks) Hooks {
	match := func(t *ToolInvocation) bool { return slices.Contains(names, t.Tool) }
	h.BeforeToolCall = scopeTool(h.BeforeToolCall, match)
	h.AfterToolCall = scopeTool(h.AfterToolCall, match)
	return h
}

// ForAgents scopes every point of h to calls made by, or on behalf of, the
// agents with these roles (D-H8): a call matches when its Agent or any role
// in DelegatedBy is listed, so a listed agent cannot escape the hook by
// delegating to a coworker. An empty roles list matches no agent.
func ForAgents(roles []string, h Hooks) Hooks {
	match := func(agent string, by []string) bool {
		if slices.Contains(roles, agent) {
			return true
		}
		return slices.ContainsFunc(by, func(r string) bool { return slices.Contains(roles, r) })
	}
	h.BeforeModelCall = scopeModel(h.BeforeModelCall, func(c *ModelCall) bool { return match(c.Agent, c.DelegatedBy) })
	h.AfterModelCall = scopeModel(h.AfterModelCall, func(c *ModelCall) bool { return match(c.Agent, c.DelegatedBy) })
	h.BeforeToolCall = scopeTool(h.BeforeToolCall, func(t *ToolInvocation) bool { return match(t.Agent, t.DelegatedBy) })
	h.AfterToolCall = scopeTool(h.AfterToolCall, func(t *ToolInvocation) bool { return match(t.Agent, t.DelegatedBy) })
	return h
}

func scopeModel(fn ModelHook, match func(*ModelCall) bool) ModelHook {
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, c *ModelCall) error {
		if !match(c) {
			return nil
		}
		return fn(ctx, c)
	}
}

func scopeTool(fn ToolHook, match func(*ToolInvocation) bool) ToolHook {
	if fn == nil {
		return nil
	}
	return func(ctx context.Context, t *ToolInvocation) error {
		if !match(t) {
			return nil
		}
		return fn(ctx, t)
	}
}

// ApprovalSource is the BlockedError.Source of calls RequireApproval denies.
const ApprovalSource = "approval"

// ApproveFunc decides whether a tool call may run. It may wait (stdin, a
// chat, a queue) but must honour ctx: a cancelled Kickoff cancels ctx. An
// error blocks the call (fail-closed), as does a nil ApproveFunc.
type ApproveFunc func(ctx context.Context, t *ToolInvocation) (bool, error)

// RequireApproval returns hooks that block calls to the named tools unless
// approve returns true (D-H9). A nil or empty tools list requires approval
// for every tool. The model sees `Tool "<name>" blocked: not approved` and
// the run continues. An approver that returns a *BlockedError (Block) has
// its own reason shown instead; one that returns a *PausedError (Pause,
// PausingApproval) stops the Kickoff to wait for a decision (D-P6). approve
// runs on the goroutine of the tool call, so concurrent tasks may call it
// concurrently; serialise in approve if needed.
func RequireApproval(tools []string, approve ApproveFunc) Hooks {
	return Hooks{BeforeToolCall: func(ctx context.Context, t *ToolInvocation) error {
		if len(tools) > 0 && !slices.Contains(tools, t.Tool) {
			return nil
		}
		if approve == nil {
			return Block("no approver configured", ApprovalSource)
		}
		ok, err := approve(ctx, t)
		if err != nil {
			if pausedOf(err) != nil {
				return err // wait for a decision (PausingApproval, D-P6)
			}
			var be *BlockedError
			if errors.As(err, &be) && be != nil {
				return be // the approver's own block and reason
			}
			return &BlockedError{Reason: "approval failed", Source: ApprovalSource, Err: err}
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return &BlockedError{Reason: "approval cancelled", Source: ApprovalSource, Err: ctxErr}
		}
		if !ok {
			return Block("not approved", ApprovalSource)
		}
		return nil
	}}
}
