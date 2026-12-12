# PR drafts for awesome-* lists

## awesome-go (https://github.com/avelino/awesome-go)

**Title:** `Add crewai-go: idiomatic Go port of CrewAI, zero dependencies`

**Body:**

- **Repo:** https://github.com/rhgs/crewai-go
- **Category:** Artificial Intelligence
- **Why it fits:** Multi-agent orchestration framework, stdlib only, stable v1
  API (v1.3.0), actively maintained (CI green on Go 1.26 and 1.27, ~94% test
  coverage, gated at 90% in CI, `-race` clean).
- **Differentiator vs. existing entries:** a multi-agent framework with
  **zero external dependencies** (`go.mod` has no `require` lines), where
  similar projects build on langchaingo or provider SDKs. Check the current
  list before claiming it is the only one.

```diff
@@ Artificial Intelligence @@
+ - [crewai-go](https://github.com/rhgs/crewai-go) - Idiomatic Go port of CrewAI (multi-agent orchestration). Zero dependencies, stdlib only.
```

---

## awesome-llm (https://github.com/Hannibal046/Awesome-LLM)

**Title:** `Add crewai-go: Go multi-agent orchestration, zero dependencies`

```diff
@@ Agent / Orchestration @@
+ - [crewai-go](https://github.com/rhgs/crewai-go) - Idiomatic Go port of CrewAI. Sequential, Hierarchical and Staged processes; ReAct + native tool calling; MCP tools; typed flows; streaming; per-agent token usage; fail-closed execution hooks. Zero dependencies.
```

---

## awesome-agents (https://github.com/kyrolabs/awesome-agents)

**Title:** `Add crewai-go: multi-agent orchestration in pure Go`

```diff
@@ Frameworks / Multi-agent @@
+ - [crewai-go](https://github.com/rhgs/crewai-go) - Go port of CrewAI. Agents, tasks, crews, processes (sequential / hierarchical / staged), typed flows, MCP tools, token usage accounting, execution hooks with human-in-the-loop approval. Web search, guardrails, structured output, facts & provenance. Zero dependencies (stdlib only).
```

---

## v1.4.0 — use when released

Bump "stable v1 API (v1.3.0)" to v1.4.0 and add "durable flows
(checkpoint/resume, pausable approvals)" after "typed flows" in the one-line descriptions.

---

## How to submit

1. Read each list's CONTRIBUTING.md (each one has its own format / categories).
2. Open a PR **one at a time** — awesome-list maintainers rarely merge bundled
   submissions.
3. Use the exact title above so reviewers see you read the conventions.
4. Expect a 1–7 day wait; some lists are slow.
