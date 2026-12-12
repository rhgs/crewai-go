package crewai

import "errors"

var (
	// ErrNoLLM is returned when an agent is executed without a configured LLM.
	ErrNoLLM = errors.New("crewai: agent without a configured LLM")
	// ErrNoAgent is returned when a task has no assigned agent and the crew
	// cannot resolve a responsible one.
	ErrNoAgent = errors.New("crewai: task without an assigned agent")
	// ErrNoTasks is returned when a crew is started with no tasks.
	ErrNoTasks = errors.New("crewai: crew without tasks")
	// ErrNoStages is returned when the staged process is used without any
	// stages.
	ErrNoStages = errors.New("crewai: staged process requires at least one stage")
	// ErrNoManager is returned when the hierarchical process is used without
	// a ManagerLLM or a ManagerAgent.
	ErrNoManager = errors.New("crewai: hierarchical process requires ManagerLLM or ManagerAgent")
	// ErrMaxIterations is returned when the agent reaches the maximum number
	// of iterations without producing a final answer.
	ErrMaxIterations = errors.New("crewai: maximum number of iterations reached")
	// ErrInvalidOutput is returned when the model returns JSON that does
	// not validate against the required schema. It wraps the underlying
	// validation error(s).
	ErrInvalidOutput = errors.New("crewai: structured output failed schema validation")
	// ErrRepairBudgetExceeded is returned when repair attempts are
	// exhausted and the model never produced valid JSON. It wraps the
	// last validation error.
	ErrRepairBudgetExceeded = errors.New("crewai: repair budget exceeded, structured output could not be validated")
	// ErrBlockedByGuardrail is returned when a guardrail rejects an output.
	// It wraps the guardrail's error so the caller can inspect the violated
	// invariant via errors.Unwrap.
	ErrBlockedByGuardrail = errors.New("crewai: output blocked by guardrail")
	// ErrNativeToolsUnsupported is returned when an agent's ToolMode is
	// "native" but its LLM does not implement ToolCallingLLM.
	ErrNativeToolsUnsupported = errors.New("crewai: agent requires native tool calling but LLM does not implement ToolCallingLLM")
	// ErrWebSearchUnsupported is returned when an agent calls WebSearch but
	// its LLM does not implement WebSearcher.
	ErrWebSearchUnsupported = errors.New("crewai: LLM does not implement WebSearcher")
	// ErrToolCallStructuredUnsupported is returned when StructuredOutput
	// has ToolCall=true but the LLM does not implement ToolCallingLLM.
	// The caller must either use a provider that supports tool calling
	// or set ToolCall=false (the default JSON-only mode).
	ErrToolCallStructuredUnsupported = errors.New("crewai: structured output with tool-call requires an LLM that implements ToolCallingLLM")
	// ErrEvaluationFailed is returned when the evaluator scores the output
	// below the pass threshold and all refinement attempts are exhausted.
	ErrEvaluationFailed = errors.New("crewai: output did not pass evaluation after all refinements")
	// ErrInvalidEvaluation is returned when the evaluator produces a response
	// that cannot be parsed as a valid evaluation result.
	ErrInvalidEvaluation = errors.New("crewai: evaluator returned an invalid response")
	// ErrOutputPathRejected is returned when Task.OutputFile is empty after
	// cleaning, escapes an OutputDir jail, or fails symlink evaluation while
	// a jail is configured (fail closed).
	ErrOutputPathRejected = errors.New("crewai: output path rejected")
	// ErrCrewRunning is returned when Kickoff is called on a Crew that
	// is already executing. One Kickoff at a time per Crew value; use
	// separate Crew instances for parallel runs.
	ErrCrewRunning = errors.New("crewai: crew already running")
	// ErrTaskDependencyCycle is returned at the start of Kickoff when the
	// Task.Context dependencies of an async crew would place a task in the
	// same wave as its dependency (a cycle, or a dependency that cannot run
	// strictly earlier). Validated before any task runs (G12, fail fast).
	ErrTaskDependencyCycle = errors.New("crewai: invalid task dependency (cycle or same-wave)")
	// ErrStreamIncomplete is returned by CollectStream when the chunk
	// channel closes without a terminal Done or Err chunk while ctx is
	// still OK (D-S14).
	ErrStreamIncomplete = errors.New("crewai: stream ended without Done or Err")
	// ErrStreamResponseTooLarge is returned when a streaming completion
	// exceeds MaxProviderResponseBytes on accumulated text or on raw HTTP
	// body bytes read (D-S8).
	ErrStreamResponseTooLarge = errors.New("crewai: stream response exceeds size limit")

	// ErrFlowRunning is returned when Run is called on a Flow that is
	// already executing. One Run at a time per Flow value (D-F9).
	ErrFlowRunning = errors.New("crewai: flow already running")
	// ErrFlowCycle is returned when the Flow step graph contains a cycle
	// or a self-dependency.
	ErrFlowCycle = errors.New("crewai: flow has a cycle")
	// ErrFlowUnknownStep is returned when a dependency or router result
	// names a step that was not registered (D-F6).
	ErrFlowUnknownStep = errors.New("crewai: flow unknown step")
	// ErrFlowNoStart is returned when a Flow has no start steps (no
	// zero-dep Listen/Router and no Start marker).
	ErrFlowNoStart = errors.New("crewai: flow has no start step")
	// ErrFlowDuplicateStep is returned when two steps share the same name.
	ErrFlowDuplicateStep = errors.New("crewai: flow duplicate step name")
	// ErrFlowStartDeps is returned when Start is used on a step that
	// declares dependencies (D-F4).
	ErrFlowStartDeps = errors.New("crewai: Start step cannot declare deps")
	// ErrFlowStore wraps every failure to save or load a checkpoint,
	// including a state that cannot be encoded as JSON. A run with a store
	// fails when a checkpoint cannot be saved (D-P11).
	ErrFlowStore = errors.New("crewai: flow store")
	// ErrFlowConflict is returned by FlowStore.Save when the checkpoint is
	// not the next one of its run: another process saved first (D-P10).
	ErrFlowConflict = errors.New("crewai: flow checkpoint conflict")
	// ErrFlowNotFound is returned when a run or checkpoint does not exist.
	ErrFlowNotFound = errors.New("crewai: flow checkpoint not found")
	// ErrFlowMismatch is returned by Resume when the checkpoint was written
	// by a different step graph or an unknown format version (D-P9).
	ErrFlowMismatch = errors.New("crewai: flow checkpoint does not match this flow")
	// ErrFlowCompleted is returned by Resume for a run that already
	// finished.
	ErrFlowCompleted = errors.New("crewai: flow run already completed")
	// ErrFlowNoStore is returned by Resume when the Flow has no store.
	ErrFlowNoStore = errors.New("crewai: flow has no store")

	// ErrSchemaRefCycle is returned when JSON Schema $ref resolution detects a cycle.
	ErrSchemaRefCycle = errors.New("crewai: JSON Schema $ref cycle")
	// ErrSchemaRefInvalid is returned for external or non-fragment $ref values.
	ErrSchemaRefInvalid = errors.New("crewai: JSON Schema $ref invalid or external")
	// ErrSchemaRefNotFound is returned when a local $ref target does not exist.
	ErrSchemaRefNotFound = errors.New("crewai: JSON Schema $ref target not found")
	// ErrSchemaRefDepth is returned when $ref resolution exceeds MaxSchemaRefDepth.
	ErrSchemaRefDepth = errors.New("crewai: JSON Schema $ref depth exceeded")

	// ErrCrewConfigTooLarge is returned when a declarative crew file exceeds
	// MaxCrewConfigBytes (D-Y9).
	ErrCrewConfigTooLarge = errors.New("crewai: crew config exceeds size limit")
	// ErrUnknownRef is returned when Build cannot resolve an llm, tool,
	// guardrail, or agent reference (D-Y5).
	ErrUnknownRef = errors.New("crewai: unknown config reference")
)
