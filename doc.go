// Package crewai is an idiomatic Go port of the CrewAI framework for
// orchestrating autonomous, collaborative AI agents.
//
// The framework revolves around four main types:
//
//   - Agent: a worker with a role, a goal, a backstory, an LLM, and tools.
//   - Task:  a unit of work with a description, an expected output, and an assignee.
//   - Crew:  groups agents and tasks and orchestrates them according to a Process.
//   - Tool:  a capability the agent can invoke during reasoning.
//
// An LLM is any type implementing the LLM interface; ready-made
// implementations live in the llm/openai, llm/anthropic, llm/ollama,
// llm/orcarouter, llm/xai, and llm/mock subpackages.
//
// # Native tool calling
//
// When an Agent's ToolMode is set to ToolModeNative and its LLM implements
// the ToolCallingLLM interface, the executor uses the provider's native
// function calling API instead of the text-based ReAct protocol. This is
// more reliable and produces structured tool_calls that the executor
// executes directly, without text parsing.
//
// Providers that support ToolCallingLLM: llm/ollama, llm/openai,
// llm/anthropic, llm/orcarouter, llm/xai, and llm/mock (scripted tool
// calls for tests).
//
// ToolTraces in TaskOutput record each native tool invocation (name, args,
// output, duration, failed) for observability. Facts from FactSource tools
// are collected the same way as in ReAct. Tool results carry ToolCallID so
// providers that require it (OpenAI tool_call_id, Anthropic tool_use_id)
// can match a result back to the call.
//
// Minimal example:
//
//	llm := openai.New("gpt-4o-mini")
//	agent := crewai.NewAgent("Poet", "Write poems", "...", llm)
//	task := crewai.NewTask("Write a haiku about Go.", "3 lines", agent)
//	crew := crewai.NewCrew([]*crewai.Agent{agent}, []*crewai.Task{task})
//	out, err := crew.Kickoff(context.Background(), nil)
//
// Orchestration can be sequential (Sequential; DAG is an alias), hierarchical (Hierarchical),
// or staged (Staged). The staged process groups tasks into stages: stages run
// in sequence, but the tasks within a single stage run concurrently. The
// output of each stage is available as context to the tasks of the following
// stages (via Task.Context). A stage marked Optional does not abort the crew
// when one of its tasks fails; otherwise the first failure aborts Kickoff.
//
//	crew := crewai.NewCrew(agents, nil)
//	crew.Process = crewai.Staged
//	crew.Stages = []crewai.Stage{
//	    {Name: "collect", Tasks: []*crewai.Task{researchA, researchB}},
//	    {Name: "synthesize", Tasks: []*crewai.Task{write}},
//	}
//
// # Async tasks (Sequential / Hierarchical)
//
// Setting Task.Async = true lets independent tasks overlap under the
// sequential and hierarchical processes (Staged is unchanged and ignores the
// flag). Dependencies are defined by Task.Context: a task starts only after
// every dependency finished in a strictly earlier wave, and results are
// folded by declaration index after each wave barrier (never by completion
// order). Cycles, self-dependencies, and duplicate task pointers fail fast at
// Kickoff with ErrTaskDependencyCycle. NewCrew applies
// AsyncMaxWorkers = DefaultAsyncMaxWorkers (8) and AsyncFailFast = true;
// override with Crew.WithAsyncMaxWorkers (0 = unlimited). Parallel groups are
// independent mid-flight; Memory AutoSave commits at the barrier (D-M7).
// See docs/concurrency.md for data races vs semantic races.
//
//	research := crewai.NewTask("research", "notes", agent).WithAsync()
//	write := crewai.NewTask("write", "markdown", agent).WithContext(research)
//
// # Streaming
//
// Optional StreamingLLM (type assert, like ToolCallingLLM) plus
// Crew.WithStream delivers final-answer text deltas on ReAct/native no-tools
// paths. Chunks carry Task/Agent for Async demux. Non-streaming LLMs emit one
// Delta+Done. See docs/llms.md and examples/streaming.
//
//	crew.WithStream(func(c crewai.StreamChunk) { fmt.Print(c.Delta) })
//
// # Token usage
//
// Providers report what they were billed with ReportUsage on the ctx they
// receive; Kickoff attaches collectors per call, task, agent and crew, so
// every call path is counted. Results: CrewOutput.Usage, UsageByAgent,
// TaskOutput.Usage, FlowResult.Usage, TaskTraceRecord.Usage, and usage
// attributes on llm_call_completed events. Built-in providers report on
// Call, CallWithTools, WebSearch and CallStream. Custom LLMs call
// ReportUsage themselves; attach a UsageCollector with ContextWithUsage to
// observe usage outside Kickoff. See docs/llms.md and examples/usage.
//
//	out, _ := crew.Kickoff(ctx, nil)
//	fmt.Println(out.Usage.TotalTokens(), out.UsageByAgent["Researcher"].InputTokens)
//
// # Lifecycle events
//
// Crew.WithEvents delivers metadata-only CrewEvent records (kickoff, task,
// llm_call, react_iteration, …) for telemetry. See examples/events.
//
//	crew.WithEvents(func(ev crewai.CrewEvent) { ... })
//
// # Structured output
//
// When a task needs typed, trustworthy data, set Task.Structured to a
// StructuredOutput configured with a JSON Schema. The executor instructs
// the model to reply with JSON only, validates the output in Go, and retries
// up to RepairMax times if validation fails. On success, Task.Output
// returns the canonicalized JSON string; on failure, it returns
// ErrRepairBudgetExceeded. The executor never returns invalid JSON or
// invented data.
//
//	schema := map[string]any{
//	    "type": "object",
//	    "properties": map[string]any{
//	        "name": map[string]any{"type": "string"},
//	    },
//	    "required": []string{"name"},
//	}
//	structured, _ := crewai.NewStructuredOutput(schema, crewai.WithRepairMax(3))
//	task.Structured = structured
//
// The built-in validator is a stdlib-only subset of JSON Schema: type,
// properties, required, enum, const, items, additionalProperties,
// minLength/maxLength (bytes), numeric and array bounds, pattern, format
// (date-time, date, time, email, uri, uri-reference, uuid, ipv4, ipv6),
// oneOf/anyOf/allOf, not, if/then/else, property counts, uniqueItems and
// local $ref. WithStrictSchema rejects unsupported keywords (unevaluated*,
// remote $ref, dependent*) at NewStructuredOutput time.
//
// WithAllowTools() runs a bounded tool gather phase (ReAct or native)
// before JSON capture; FactSource facts are preserved. If gather hits
// MaxIterations without a clean stop, the task records a warning and
// still proceeds to capture.
//
// # Agentic loop
//
// By default an agent uses a single-pass ReAct executor. For tasks that
// benefit from self-assessment and iterative refinement, set Agent.Loop (or
// Task.Loop) to an AgenticLoop, which follows a
// Plan-Execute-Evaluate-Refine cycle: the agent plans, executes, evaluates its
// output against the expected output, and refines it up to MaxRefinements
// times. An optional separate evaluator agent (WithEvaluator) can score the
// output independently.
//
//	agent.Loop = crewai.NewAgenticLoop(
//	    crewai.WithMaxRefinements(3),
//	    crewai.WithPassThreshold(80),
//	)
//
// If the output never passes evaluation, Kickoff returns ErrEvaluationFailed;
// if the evaluator returns an unparseable response, ErrInvalidEvaluation.
//
// # Guardrails
//
// Guardrails are code-enforced post-output validation hooks that block
// publication of outputs violating business invariants. Set Crew.Guardrails
// for crew-level checks (run after all tasks) or Task.Guardrail for
// task-level checks (run at task completion). If a guardrail returns a
// non-nil error, Kickoff returns ErrBlockedByGuardrail and the output is
// never partially returned. Guardrails complement structured output:
// schema checks the shape, guardrails check the meaning.
//
//	crew.Guardrails = []crewai.Guardrail{
//	    func(_ context.Context, out *crewai.CrewOutput) error {
//	        if len(out.Final) < 10 {
//	            return fmt.Errorf("output too short")
//	        }
//	        return nil
//	    },
//	}
//
// # Execution hooks
//
// Hooks intercept every model and tool call the core makes: BeforeModelCall,
// AfterModelCall, BeforeToolCall and AfterToolCall. A hook can observe the
// call, edit it (ModelCall.Messages / Tools / Response / ToolResponse,
// ToolInvocation.Input / Output) or block it by returning an error. Attach
// hooks per crew with Crew.WithHooks or per context with ContextWithHooks
// (context hooks are outer: they run first on before points and last on
// after points).
//
// Hooks are fail-closed: any error, and any recovered panic, blocks. A
// blocked tool call is reported to the model as
// `Tool "<name>" blocked: <reason>` and the run continues (ToolTrace.Blocked
// is set); a blocked model call, manager call or call inside a delegated
// coworker fails with an error matching ErrBlocked. Plain hook errors reach
// the model only as "blocked by policy".
// Every block emits a hook_blocked event. Helpers: ForTools, ForAgents and
// RequireApproval. Hooks may be called concurrently and must be
// concurrency-safe. See docs/hooks.md and examples/hooks.
//
//	crew.WithHooks(crewai.RequireApproval([]string{"http_fetch"},
//	    func(ctx context.Context, t *crewai.ToolInvocation) (bool, error) {
//	        return askOperator(ctx, t.Tool, t.Input)
//	    }))
//
// # Facts & provenance
//
// A Fact is data from a deterministic connector tool, never from the LLM.
// Use NewFactSourceTool to create a tool that produces facts. Facts are
// collected by the executor after successful tool calls and attached to
// CrewOutput.Facts and TaskOutput.Facts. Use AllFactsProvenanced in a
// guardrail to enforce that every fact has source and payload hash.
//
//	tool := crewai.NewFactSourceTool("cnpj_lookup", "...", fn, factsFn)
//	crew.Guardrails = []crewai.Guardrail{
//	    func(_ context.Context, out *crewai.CrewOutput) error {
//	        return crewai.AllFactsProvenanced(out.Facts)
//	    },
//	}
//
// # Web search
//
// The framework supports web search in two complementary patterns:
//
// Agent-driven — the agent's Go code decides what to search, when, and how
// many results to fetch. Any LLM that implements the optional WebSearcher
// interface can be searched directly via the SearchWeb helper:
//
//	type WebSearcher interface {
//	    WebSearch(ctx context.Context, query string, max int) ([]SearchHit, error)
//	}
//
//	hits, err := crewai.SearchWeb(ctx, llm, "Go programming", 5)
//
// SearchHit is a single result with Title, URL, and Content (a short
// snippet, not the full page).
//
// Providers that implement WebSearcher:
//
//   - llm/ollama  — POST /api/web_search (pure search, no model invocation).
//     Works with both Ollama Cloud and local Ollama (if the endpoint is
//     available).
//   - llm/openai  — uses web_search_options (NOT the tools field) with a
//     search-capable model (gpt-4o-search-preview, gpt-5-search-api, etc.).
//     The model is invoked, so this consumes tokens.
//   - llm/anthropic — uses the web_search_20250305 server tool. The model
//     searches and returns web_search_tool_result content blocks.
//     Consumes tokens.
//   - llm/xai     — delegates to the OpenAI-compatible client (same
//     web_search_options wire format). Requires a search-capable model.
//   - llm/orcarouter — delegates to the OpenAI-compatible client (same
//     web_search_options wire format). Requires a search-capable model.
//
// If the LLM does not implement WebSearcher, SearchWeb returns
// ErrWebSearchUnsupported.
//
// Model-driven — the WebSearchTool (in the tools package) is a Tool that
// also implements FactSource. It searches the web via a pluggable
// SearchProvider and returns formatted results for the ReAct observation.
// The LLM decides when to search.
//
//	import "github.com/rhgs/crewai-go/tools"
//
//	tool := tools.NewWebSearch(tools.NewWikipediaSearch())
//	agent.WithTools(tool)
//
// Available SearchProvider implementations:
//
//   - Wikipedia (default, free, no API key) — searches Wikipedia articles.
//   - LangSearch (100% free) — general web search, requires API key.
//   - Serpstack (1000 requests/month free) — requires API key.
//   - DuckDuckGo (optional, may be rate-limited or blocked) — no API key.
//   - Google Custom Search (requires API key + CX ID).
//   - Brave Search (requires API key).
//
// All URLs returned by any provider are filtered through SSRF protection:
// non-http(s) schemes, loopback/private/link-local/unspecified addresses are
// blocked, and domain names are resolved via DNS to prevent rebinding attacks.
// Fail-closed: unresolvable hosts are blocked.
//
// # HTTP fetch and file tools
//
// tools.HTTPFetch is an SSRF-safe GET (deny-by-default allowlist, max 3
// re-validated redirects, MaxToolOutputBytes cap). tools.FileRead and
// tools.FileWrite jail paths with the same EvalSymlinks helper as
// Task.OutputDir; write is off until WithAllowWrite; NUL bytes are rejected
// unless WithAllowBinary. RAG is a docs/example pattern (no vector DB).
//
//	ht := tools.NewHTTPFetch(tools.WithHTTPAllowlist("api.example.com"))
//	fr := tools.NewFileRead("/var/data")
//
// # Flows
//
// Flow[S] is an event-driven runner over typed state (D-F1). Register steps
// with Start / Listen / Router (no reflection). Parallel ready steps share
// *S (caller owns sync). Traces fold by registration order. Concurrent Run
// returns ErrFlowRunning. See docs/flows.md.
//
//	f := crewai.NewFlow[MyState]().
//	    Start("boot", stepBoot).
//	    Listen("work", stepWork, "boot")
//	res, err := f.Run(ctx, MyState{})
//
// With WithStore, a flow saves a FlowCheckpoint at every barrier (state as
// JSON, step statuses, traces, usage) and Resume continues a run from its
// last checkpoint after a crash, a deploy or a cancellation. Finished steps
// do not run again; an interrupted step does, so steps should be
// idempotent. Stores: NewMemoryFlowStore, OpenFileFlowStore (one file per
// checkpoint, atomic writes, conflicts across processes) or any FlowStore.
// A checkpoint that cannot be saved fails the run (ErrFlowStore).
//
//	store, err := crewai.OpenFileFlowStore("/var/lib/myapp/flows")
//	res, err := f.WithStore(store).Run(ctx, MyState{})
//	res, err = f.Resume(ctx, res.RunID) // later, maybe in another process
//
// A step, hook or approver can return Pause(key, reason) to wait for a
// decision without holding a goroutine: the flow saves a paused checkpoint
// and returns a *PausedError (ErrPaused); Resume(ctx, runID, feedback...)
// runs the paused step again with the FlowFeedback on its ctx
// (FlowFeedbackFor). PausingApproval is an ApproveFunc for RequireApproval
// that pauses a crew's tool call this way.
//
// CompareFlowCheckpoints reports what changed between two checkpoints of a
// run (state as JSON Pointer paths, step statuses, usage); CompareFlowState
// compares two JSON states. WithFlowReadOnly opens a FileFlowStore without
// writing to it, and the crewai-flow command (cmd/crewai-flow) lists,
// prints and diffs checkpoints from the shell.
//
// # Declarative crews
//
// LoadCrew / LoadCrewFile parse a JSON-subset document (no YAML parser;
// stdlib encoding/json). Build wires llm/tools/guardrail by name from
// caller maps (unknown refs fail closed). See docs/declarative.md.
//
//	cfg, err := crewai.LoadCrewFile("crew.json")
//	crew, err := cfg.Build(crewai.WithLLMMap(map[string]crewai.LLM{"echo": llm}))
//
// # Trace export
//
// TraceRecorder captures per-task JSONL records during Kickoff. Default is
// metadata-only; WithTraceBodies(true) opts into redacted bodies. Save writes
// 0600 JSONL to a caller-trusted path. See docs/training.md.
//
//	rec := crewai.NewTraceRecorder()
//	crew.WithTracer(rec)
//	_ = rec.Save("traces.jsonl")
//
// # Memory
//
// Setting Crew.Memory = true ensures an InMemory MemoryStore for the Kickoff
// (permanent v0.x alias). Later tasks with no explicit Task.Context receive
// recalled memory from the committed snapshot. MemorySnapshot returns the
// short-term *Memory when that is the active store.
//
// *Memory also implements MemoryStore. MemoryEntry adds ID/Scope/CreatedAt/
// Metadata/Embedding on top of MemoryRecord; MemoryQuery bounds recall
// (Limit, MaxChars, hard cap MaxMemoryQueryLimit; Content is capped at
// MaxMemoryEntryBytes on Put). Crew.MemoryStore + Crew.MemoryPolicy wire
// AutoSave/inject into Kickoff. During parallel waves/stages, AutoSave is
// buffered per task and committed at the barrier in declaration order (D-M7);
// next-wave inject sees only the committed snapshot. Prefer WithContext over
// Memory as the merge channel for parallel siblings.
//
//	crew.Memory = true
//	crew.MemoryPolicy = crewai.NewMemoryPolicy()
//	var store crewai.MemoryStore = mem // *crewai.Memory
//	hits, _ := store.Query(ctx, crewai.MemoryQuery{Text: "revenue", Limit: 5})
//
// OpenFileStore(dir) provides a durable JSONL backend (caller-trusted root,
// app owns Close). Crew.Embed + MemoryPolicy.AutoEmbed persist vectors at the
// commit barrier; Query with MemoryQuery.Embedding ranks by cosine. See docs/memory.md.
//
// Crew.EnableMemoryTools (default false) auto-attaches recall_memory and
// remember at Kickoff (D-MT2). NewRecallMemoryTool / NewRememberTool attach
// explicitly. remember Puts immediately (D-MT4); recall uses text and, when
// Crew.Embed is set, cosine ranking (D-MT3). Input is capped at
// MaxToolArgsBytes; output at MaxToolOutputBytes (D-MT5). Store/embed errors
// in the observation are redacted. Crew.Embed is serialized with AutoEmbed.
// Memory=true alone does not expose the tools. DAG is an alias for Sequential
// (D-A7); pair with Crew.WithAsyncAll when every task should be wave-eligible.
//
// # Logging
//
// crewai-go uses log/slog (structured logging) from the standard library.
// Inject a custom *slog.Logger via the WithLogger method on Crew and Agent:
//
// NOTE: Debug logs include the full LLM output and tool inputs; warn logs
// include upstream error messages (which providers may render with request
// details). Prefer LevelInfo/LevelError in production, or wrap the handler
// with RedactHandler to mask likely API keys, Bearer tokens, and query-string
// secrets (best-effort, opt-in):
//
//	log := slog.New(crewai.RedactHandler(
//	    slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}),
//	))
//	crew := crewai.NewCrew(agents, tasks).WithLogger(log)
//
// If no logger is provided, Kickoff creates a text-format logger on stderr.
// The level is LevelDebug when Crew.Verbose is true and LevelError otherwise
// (matching the legacy behavior, where only Verbose=true emitted any logs).
// When WithLogger is used, the injected logger is used as-is — the caller
// controls level, handler, and destination. Agent.Execute, when called
// standalone (without a crew), falls back to slog.Default() unless
// Agent.WithLogger is used.
//
// Only one Kickoff may run at a time on a given *Crew; a concurrent call
// returns ErrCrewRunning. Task.OutputFile paths are cleaned; optional
// Task.OutputDir / Crew.OutputDir jails writes (symlink-aware, fail closed).
//
// # MCP (Model Context Protocol)
//
// The subpackage mcp/ exposes tools from external MCP servers as
// crewai.Tool values. The original inputSchema is preserved verbatim
// (the adapter implements SchemaProvider) so native tool calling
// receives the real schema. Configuration can be programmatic
// (mcp.New + mcp.Initialize) or via a JSON file (mcp.LoadConfig).
// See docs/en/mcp.md (or docs/pt-BR/mcp.md) for usage and security
// notes.
//
// The HTTP client defaults to DefaultHTTPTimeout (30s); override with
// WithHTTPTimeout, WithHTTPClient, or JSON servers[].timeout. Prefer
// FilterTools and WithDescriptionLimit when attaching catalogs.
//
//	clients, _ := mcp.LoadConfig(ctx, "/etc/mcp.json", "auditor", "1.0.0")
//	var tools []crewai.Tool
//	for _, c := range clients {
//	    ts, _ := c.ListTools(ctx)
//	    ts = mcp.FilterTools(ts, map[string]struct{}{"search_docs": {}})
//	    for _, t := range ts {
//	        tools = append(tools, mcp.NewToolAdapter(c, t, mcp.WithDescriptionLimit(500)))
//	    }
//	}
//	agent.WithTools(tools...)
//
// # Per-task warnings (graceful degradation)
//
// A task may record non-fatal diagnostics when a secondary source was
// unavailable or a non-critical step failed, while the task itself
// still succeeds. Recorded warnings are aggregated into TaskOutput.Warnings
// and CrewOutput.Warnings in execution order — distinct from Stage.Optional,
// which concerns TASK FAILURE not partial success.
//
// Use Task.AddWarning from the agent code, or crewai.AddWarningFromCtx
// from inside a Tool that has only context.Context to work with:
//
//	crewai.AddWarningFromCtx(ctx, "secondary source timeout")
//
// The Crew executor injects the current Task as a WarningSink into ctx
// before invoking tools; Agent.Execute standalone does not inject a sink
// (calls become silent no-ops).
//
// # Progress observability
//
// Crews emit real-time progress events through a ProgressFunc set via
// Crew.WithProgress. Events include stage_started, stage_completed,
// task_started, task_completed, and tool_invoked (both ReAct and native
// tool calling paths). The callback runs from multiple goroutines when
// stages run in parallel — it MUST be thread-safe, like an slog.Handler.
// A panic inside the callback is recovered and logged; Kickoff continues.
// Progress payloads carry only metadata (Stage, Task, Agent, Event, Tool,
// Duration, Err) — never prompt bodies, LLM outputs, or tool inputs.
//
//	crew.WithProgress(func(p crewai.Progress) {
//	    fmt.Printf("%s/%s/%s tool=%s dur=%s\n",
//	        p.Stage, p.Task, p.Agent, p.Tool, p.Duration)
//	})
//
// # Structured output via tool-call
//
// When a StructuredOutput is configured with WithToolCall(), the executor
// declares a synthetic ToolSpec named "emit_result" whose Parameters are
// the JSON Schema, instructs the model to call it exactly once, and
// parses the call's arguments as the validated output. This is the
// reliable path for providers (notably Ollama Cloud) that do not honour
// structured outputs via the `format` parameter.
//
//	structured, _ := crewai.NewStructuredOutput(schema, crewai.WithToolCall())
//	task.Structured = structured
//
// Tool-call mode requires the agent's LLM to implement ToolCallingLLM;
// otherwise it returns ErrToolCallStructuredUnsupported. The default
// JSON-only mode remains unchanged for backward compatibility.
//
// # Inter-agent delegation
//
// NewDelegationTool(roster) exposes the delegate_to_coworker tool so an
// agent can ask a peer mid-reasoning. Targets must set AllowDelegation.
// Nested calls honor DefaultMaxDelegationDepth with cycle/self guards.
// Crew.EnableDelegationTool (default false) auto-attaches the tool at
// Kickoff; Crew implements DelegationRoster via PeerAgents().
//
//	researcher.AllowDelegation = true
//	crew.EnableDelegationTool = true
//	// or: writer.WithTools(crewai.NewDelegationTool(crew))
//
// # Compatibility
//
// v1.x is additive. Exported identifiers in this package and in llm/*,
// tools, and mcp, documented defaults, and sentinel error identity
// (errors.Is) do not break without a v2 module path. There is no
// experimental API: helpers such as DelegationRoster,
// ContextWithAgentRole, ContextWithEvents, and ContextWithKickoffID are
// supported. internal/ packages, examples, and log message wording are
// not part of the compatibility contract. See README Compatibility.
package crewai
