# Execution hooks

> **Languages:** **English** (current) · [Português](pt-BR/hooks.md)

Execution hooks intercept every model call and every tool call a crew makes.
A hook can **observe** the call, **edit** it, or **block** it. Use hooks to
gate tools behind human approval, redact secrets from prompts, filter what a
model may see, or sanitise a response before it reaches the task output.

Hooks run before a side effect happens. Guardrails (`Crew.Guardrails`,
`Task.Guardrail`) check the final output after everything has run. The two
work together.

Available since **v1.3.0**. Runnable example: [`examples/hooks`](../examples/hooks)
(offline).

## The four points

```go
type Hooks struct {
    BeforeModelCall ModelHook // func(ctx, *ModelCall) error
    AfterModelCall  ModelHook
    BeforeToolCall  ToolHook  // func(ctx, *ToolInvocation) error
    AfterToolCall   ToolHook
}
```

Nil fields are skipped. A hook returns `nil` to let the call go on, or an
error to block it.

| Point | Sees | May edit | An error… |
|---|---|---|---|
| `BeforeModelCall` | `Agent`, `Task`, `Model`, `Purpose`, `Iteration`, `Messages`, `Tools` | `Messages`, `Tools` | blocks the call: the LLM is not called and the call fails |
| `AfterModelCall` | the same, plus `Response` or `ToolResponse`, `Err`, `Blocked` | `Response`, `ToolResponse` | fails the call |
| `BeforeToolCall` | `Agent`, `Task`, `Tool`, `CallID`, `Native`, `Iteration`, `Input` | `Input` | blocks the call: the tool does not run and the model is told it was blocked |
| `AfterToolCall` | the same, plus `Output`, `Err`, `Blocked` | `Output` | withholds the result: the model gets the block message instead |

Hooks cover every call site: the ReAct loop, the no-tools answer (streaming
or not), native tool calling, structured output (gather and capture), the
agentic loop (plan, evaluate, rewrite) and the hierarchical manager. Every
tool the model can run goes through the tool hooks, including
`delegate_to_coworker`, `recall_memory` / `remember`, MCP tools and the
`tools` package. Calls the core rejects before a tool runs (an unknown tool
name, or native arguments from the model that fail the size or depth checks)
do not reach the tool hooks.

### Purpose

`ModelCall.Purpose` says what the call is for, so a hook can skip calls it
does not care about:

| Constant | Value | Call |
|---|---|---|
| `PurposeReact` | `react` | ReAct loop turn (text tools) |
| `PurposeAnswer` | `answer` | no-tools answer (may stream) |
| `PurposeTools` | `tools` | native tool-calling turn |
| `PurposeGather` | `gather` | structured output: tool gather phase |
| `PurposeStructured` | `structured` | structured output: JSON capture or repair |
| `PurposePlan` | `plan` | agentic loop: plan |
| `PurposeEvaluate` | `evaluate` | agentic loop: evaluation and its repair |
| `PurposeRewrite` | `rewrite` | agentic loop: rewrite-only refinement |
| `PurposeManager` | `manager` | hierarchical manager choosing an agent |

The same value is the `purpose` attribute of the `llm_call_*` events.

`Iteration` is the loop iteration for `react`, `tools` and `gather`, the
repair attempt for `structured`, and the refinement round for `evaluate`
and `rewrite`. It is 0 for `plan`, `answer` and `manager`.

## Attaching hooks

Per crew:

```go
crew.WithHooks(redact, approval) // run in this order
```

Per context, for every crew kicked off with that ctx (including crews inside
`Flow` steps):

```go
ctx = crewai.ContextWithHooks(ctx, auditHooks)
out, err := crew.Kickoff(ctx, nil)
```

### Order

Hooks nest like an onion. Context hooks are the outer layer; crew hooks
are attached at `Kickoff`, inside them.

- **Before points** run outer to inner: context hooks, then crew hooks in the
  order given to `WithHooks`.
- **After points** run inner to outer: the reverse.

With `ContextWithHooks(ctx, A)` and `crew.WithHooks(B, C)`:

```text
BeforeModelCall: A → B → C → model → AfterModelCall: C → B → A
```

The first before hook that returns an error stops the chain; the hooks after
it do not run.

## Editing

```go
redact := crewai.Hooks{
    BeforeModelCall: func(_ context.Context, c *crewai.ModelCall) error {
        for i, m := range c.Messages {
            c.Messages[i].Content = strings.ReplaceAll(m.Content, apiKey, "[secret]")
        }
        return nil
    },
}
```

- **Messages are a copy.** Edits apply to this call only and never leak into
  the agent's conversation. The copy is shallow: replace a `Message` rather
  than mutating its `ToolCalls` slice in place.
- **Filtering `Tools`** is enforced. A tool removed from `ModelCall.Tools`
  cannot run on that turn even if the model names it; the model is told the
  tool does not exist.
- **`ToolResponse`** (native tool calling) may be edited, including its
  `ToolCalls`. Each tool call still goes through the argument checks before a
  tool runs. Setting it to nil fails the call.
- **Edited tool `Input`** on native calls is checked again against
  `MaxToolArgsBytes` and `MaxToolArgsDepth`. If it fails, the model gets
  `Error: …` and `ToolTrace.Failed` is set.
- **Edited tool `Output`** is truncated again to `MaxToolOutputBytes`.

## Blocking

Return an error to block. `Block` gives the model a reason and tags the
policy:

```go
noWrites := crewai.ForTools([]string{"write_file"}, crewai.Hooks{
    BeforeToolCall: func(context.Context, *crewai.ToolInvocation) error {
        return crewai.Block("writing files is disabled", "policy")
    },
})
```

What happens next depends on the point:

| Blocked | Result |
|---|---|
| Tool call (before) | The tool does not run. The model gets `Tool "write_file" blocked: writing files is disabled` and the run continues. `ToolTrace.Blocked` is set. |
| Tool result (after) | The tool ran, but the model gets the block message instead of the result. Facts from that call are dropped. |
| Model call (before or after) | The call fails. `Kickoff` returns an error that matches `errors.Is(err, crewai.ErrBlocked)`. |
| Hierarchical manager call | `Kickoff` fails. It does **not** fall back to the first agent (other manager errors still do). |

Every block emits a `hook_blocked` event (`WithEvents`) with `Agent`, `Task`,
`Tool` and the attributes `point` (`before_model_call`, `after_model_call`,
`before_tool_call`, `after_tool_call`), `reason` (redacted) and `source`.

```go
var be *crewai.BlockedError
if errors.As(err, &be) {
    log.Printf("blocked by %s: %s", be.Source, be.Reason)
}
```

### Fail-closed

Hooks fail closed: **any** error blocks, not only `*BlockedError`.

- A plain error is wrapped in a `*BlockedError` whose `Reason` is the error
  text and whose `Err` is the original, so `errors.Is` still finds it.
- A panic in a hook is recovered and blocks with `Source: "panic"` and
  `Reason: "hook panicked"`.

This is the opposite of CrewAI Python, on purpose: an approval hook whose
backend is down must not approve.

### After hooks always run

After hooks run for every call that reached the before point, including
failed and blocked ones. `Err` holds the error (or the block error) and
`Blocked` says a before hook blocked the call. On an already-blocked call,
errors returned by after hooks are ignored.

## Helpers

### ForTools and ForAgents

```go
crewai.ForTools([]string{"http_fetch", "write_file"}, h) // tool points only fire for these tools
crewai.ForAgents([]string{"Researcher"}, h)             // every point only fires for this role
```

`ForTools` scopes only the tool points; the model points of `h` are
returned unchanged. An empty list matches nothing.

### RequireApproval

```go
approval := crewai.RequireApproval([]string{"http_fetch"},
    func(ctx context.Context, t *crewai.ToolInvocation) (bool, error) {
        return askOperator(ctx, t.Agent, t.Tool, t.Input) // stdin, chat, queue…
    })
crew.WithHooks(approval)
```

- The tool runs only if the `ApproveFunc` returns `true`. If it returns
  `false`, the model gets `Tool "http_fetch" blocked: not approved` and the
  run continues.
- An error, a nil `ApproveFunc` and a cancelled ctx all block (fail-closed).
  The block's `Source` is `crewai.ApprovalSource` (`"approval"`).
- A nil or empty tools list requires approval for **every** tool.
- The approver may wait for a person, but it must honour `ctx`: cancelling
  the Kickoff cancels it.

## Streaming

Before hooks run before the stream starts. After hooks see the assembled
text once the stream ends. If an after hook changes `Response`, the task
output uses the new text, but deltas already sent to `WithStream` cannot be
recalled. To sanitise streamed text, filter it in the `StreamFunc` too.

## Concurrency

Hooks are called on the goroutine of the call they intercept. Async waves and
parallel stages call them concurrently, so **hooks must be safe for
concurrent use**. `RequireApproval` does not serialise approvals; do it in the
`ApproveFunc` if your approval channel needs it. See
[Concurrency](concurrency.md).

## Security notes

- Hooks are trusted application code. They see full prompts and tool input;
  do not log them unredacted.
- Hook edits never bypass existing checks: edited native input is re-validated,
  edited output is re-truncated, and the `HTTPFetch` SSRF checks and the file
  jail live inside the tools, so they still run.
- The `reason` in `hook_blocked` events is redacted, because it may quote
  tool input. The model sees the reason as written.

## Cost

With no hooks attached, a call costs one context lookup more than before.

## Not covered

- Hooks around a whole `Kickoff` or a `Flow` step: in Go you own the code
  around those calls. Events already report them.
- A global hook registry: hooks are scoped to a crew or a context.
- Hooks in declarative crews (`LoadCrew`): set them on the built `*Crew`.

Design notes: [`Plan/PLAN.hooks.md`](../Plan/PLAN.hooks.md).
