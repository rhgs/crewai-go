# Plan — Go Toolchain Upgrade

> **Languages:** **English** (current) · [Português](PLAN.go-upgrade.pt-BR.md)

> **Status:** Implemented. Phases 1–3 (option A) in PR #59; Phase 4
> (option B, `go 1.26` minimum, CI on 1.26.x + 1.27.x) ships in v1.1.0
> (2026-12-04). Option C (1.27) still waits on `govulncheck`.
> **Scope:** Move the pinned toolchain, CI matrix and docs off the EOL Go
> 1.24/1.25 lines onto a supported, CVE-free line, and decide whether to raise
> the module's language version. No application code changes.

---

## 1. Why now

The versioned pre-commit hook (`scripts/pre-commit`) pins
`GOTOOLCHAIN=go1.25.13`. That toolchain is now EOL and its standard library has
known CVEs, so `govulncheck` fails and **blocks every commit** — including the
pending OrcaRouter change. This is a toolchain problem, not a problem in the
module: the repository has **zero external dependencies** (`go.mod` has no
`require`, there is no `go.sum`), so every reported vulnerability comes from the
Go standard library shipped with the toolchain.

Go's support policy keeps the two most recent major releases. As of December
2026 the supported lines are **Go 1.27** (current) and **Go 1.26**; Go 1.24 and
1.25 no longer receive security patches.

### 1.1 Verified toolchain matrix (this machine, Dec 2026)

| Toolchain | `govulncheck ./...` | `go build/vet/test -race` |
|---|---|---|
| go1.24.9 (local SDK) | 32 stdlib vulns | OK |
| go1.25.13 (hook pin) | 11 stdlib vulns | OK |
| go1.26.9 | 2 stdlib vulns | OK |
| **go1.26.11** | **No vulnerabilities found** | **OK** |
| go1.27.4 | `govulncheck` v1.10.0 cannot analyze the 1.27 stdlib (loader errors on 1.27-only syntax) | OK |

Conclusion: **go1.26.11 is the highest version that both clears `govulncheck`
and is still supported.** Go 1.27 is a build/test-valid target but cannot be
used for the vulnerability gate until `govulncheck` supports the 1.27 stdlib.

## 2. Current state

| File | Current value |
|---|---|
| `go.mod` | `go 1.24`, `toolchain go1.24.9` |
| `.github/workflows/ci.yml` | `go-version: ['1.24.x']` |
| `scripts/pre-commit` | `GOTOOLCHAIN=go1.25.13 govulncheck ./...` |
| `README.md` / `README.pt-BR.md` | "Go 1.24+" |
| `CONTRIBUTING.md` / `CONTRIBUTING.pt-BR.md` | "Go 1.24+"; hook note says "Go 1.25.x toolchain" |
| `docs/getting-started.md` / `docs/pt-BR/getting-started.md` | "Go 1.24+" |
| `Plan/PLAN.md` / `Plan/PLAN.pt-BR.md` | toolchain-pin note (`toolchain go1.24.9`, CI `1.24.x`) |

The README badge reads `go.mod` dynamically, so it needs no edit.

## 3. Target

- **Toolchain (build-time):** `go1.26.11` — verified clean.
- **Language directive (`go`):** decision **D-G1** below.
- **Do not target 1.27 yet** — blocked by the `govulncheck` tooling gap.

## 4. Decisions

### D-G1 — Raise the language directive or not?

| Option | Change | Consumer impact | Recommendation |
|---|---|---|---|
| **A. Keep `go 1.24`, pin toolchain 1.26.11** | `go 1.24` + `toolchain go1.26.11` | None. Builds prefer a patched stdlib; consumers keep using their own toolchain. | **Do now** — unblocks commits with zero compatibility risk. |
| **B. Bump to `go 1.26`** | `go 1.26` + `toolchain go1.26.11` | Users on Go 1.24/1.25 can no longer build the module. Both are EOL, so this is a deliberate support-window cut. | **Next minor release**, with a CHANGELOG note. |
| C. Bump to `go 1.27` | `go 1.27` + `toolchain go1.27.4` | Largest jump; `govulncheck` gate unusable today. | Defer until `govulncheck` supports 1.27. |

Note: a dependency's `toolchain` line is ignored by consumers; only the `go`
line raises the minimum. So Option A is safe for a v1 library.

### D-G2 — CI matrix

- Option A: `['1.24.x', '1.26.x']` — declared minimum + patched supported line.
- Option B: `['1.26.x', '1.27.x']` — supported lines only.

Recommendation: follow D-G1 (A → first row, B → second row). The `1.24.x` job
only validates the declared minimum for compatibility; it is not a security
gate (CI does not run `govulncheck`).

**Required:** set `GOTOOLCHAIN: local` on the job. Otherwise the
`toolchain go1.26.11` line makes the `1.24.x` Go installed by `setup-go`
switch itself to 1.26.11, and Go 1.24 is never actually tested.

### D-G3 — Hook pin

Replace `go1.25.13` with `go1.26.11` and update the hook comment. There is
**no** fallback to the local toolchain: `GOTOOLCHAIN=goX` forces a download,
so offline without the toolchain the hook fails — it now checks first and
fails with a clear message. Keep the pin explicit rather than relying on the
`go.mod` toolchain line: with `GOTOOLCHAIN=auto` a newer local Go (1.27)
would win, and `govulncheck` v1.10.0 cannot load the 1.27 stdlib.

## 5. Implementation steps

### Phase 1 — Unblock commits (minimal)

1. `scripts/pre-commit`: `GOTOOLCHAIN=go1.25.13` → `GOTOOLCHAIN=go1.26.11`;
   update the comment ("patched toolchain (go1.26.x)").
2. `go.mod`: `toolchain go1.24.9` → `toolchain go1.26.11` (keep `go 1.24` under
   Option A).
3. Verify: `GOTOOLCHAIN=go1.26.11 govulncheck ./...` → *No vulnerabilities found*.

### Phase 2 — CI

4. `.github/workflows/ci.yml`: update the matrix per D-G2.

### Phase 3 — Docs and changelog

5. `CONTRIBUTING.md` / `CONTRIBUTING.pt-BR.md`: "Go 1.25.x toolchain" →
   "Go 1.26.x toolchain" in the pre-commit note.
6. `Plan/PLAN.md` / `Plan/PLAN.pt-BR.md`: update the toolchain-pin paragraph.
7. `CHANGELOG.md` / `CHANGELOG.pt-BR.md`: add an `[Unreleased]` entry.

### Phase 4 — Optional policy cut (D-G1 Option B)

8. `go.mod`: `go 1.24` → `go 1.26`.
9. `README.md`, `README.pt-BR.md`, `CONTRIBUTING*`, `docs/getting-started*`:
   "Go 1.24+" → "Go 1.26+".
10. Release note: raising the `go` directive is a support-window change.

## 6. Verification

```bash
GOTOOLCHAIN=go1.26.11 gofmt -l .
GOTOOLCHAIN=go1.26.11 go vet ./...
GOTOOLCHAIN=go1.26.11 go build ./...
GOTOOLCHAIN=go1.26.11 go test -race ./...
GOTOOLCHAIN=go1.26.11 govulncheck ./...     # must print: No vulnerabilities found
```

Also run the coverage gate from CI (>= 90% total) and confirm the pre-commit
hook passes on a real commit.

## 7. Risks and rollback

- **Offline builds:** the `toolchain` line may trigger a download on machines
  without go1.26.11. `setup-go` caches it in CI; contributors get it once.
- **`govulncheck` on 1.27:** documented gap, not a blocker for 1.26.
- **Raising `go` (Option B):** breaks users on Go 1.24/1.25; do it in a minor
  release with a note, never in a patch.
- **Rollback:** revert `go.mod`, `scripts/pre-commit` and `ci.yml` in one commit;
  no runtime behavior depends on these values.

## 8. Non-goals

- Adopting new language features from 1.26/1.27 (no code changes needed).
- Replacing `govulncheck` with another SCA tool.
- Pinning GitHub Actions by SHA (tracked separately in the security review).
