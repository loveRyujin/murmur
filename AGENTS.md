# AGENTS.md — Engineering & Agent Workflow Guidelines

This document defines mandatory engineering standards and execution protocols for all AI coding agents operating in the **Murmur** repository (`Go` + `Viva` lightweight system status monitor). Every agent session MUST read and strictly follow these rules before making changes.

---

## 1. Core Workflow: Design First, Code Second, Verify Always

**Never jump straight into writing or modifying application code.** Every task must progress sequentially through three gated phases:

### Phase 1: Requirements Analysis & Technical Design
1. **Understand Context**: Read [`README.md`](README.md) and local reference docs under `docs/architecture.md` (note: `docs/` is gitignored for local reference; read from the primary checkout if running inside a Git worktree) to align with Murmur's module boundaries, threading model, and strict resource budgets.
2. **Clarify & Specify**: Before touching source files, produce a concise requirements & technical design summary covering:
   - Scope, user-visible behavior, and non-goals.
   - Affected packages (`cmd/murmur`, `internal/collector`, `internal/tray`, `internal/ui`, `internal/platform`, `internal/config`).
   - Data structures, concurrency/wakeup paths, edge cases, and failure modes.
   - Test strategy (unit tests, race checks, zero-allocation benchmarks, cross-compilation checks).
3. **Design Gate**: Confirm alignment with the user (or verify explicit sign-off on an approved plan) before entering implementation. If requirements are ambiguous, ask targeted questions first instead of guessing.

### Phase 2: Implementation
Implement changes strictly within the approved design scope while respecting project-wide architectural invariants and modern Go conventions (see [Section 2](#2-modern-go-standards--references)):
- **UI Thread Discipline**: All Viva window operations and UI model reads/writes MUST execute on the main UI thread; background goroutines communicate exclusively via immutable snapshots and `Invalidator.Post`.
- **Zero-Allocation Hot Paths**: Per-second sampling consumers and chart/tray redraw paths MUST avoid heap allocations (`0 allocs/op` on steady-state render paths) and skip redundant updates when visual state is unchanged.
- **Pure Go & Build-Tag Isolation**: Keep `CGO_ENABLED=0` compatibility intact. Isolate OS-specific syscalls behind explicit build tags (`//go:build windows`, `//go:build darwin`) under `internal/platform`.

### Phase 3: Automated Testing & Build Verification
Code is **not** considered implemented until static checks, modernizer checks, and tests are written and passing:
1. Run static analysis and Go modernizer verification (must produce an empty diff):
   ```bash
   go vet ./...
   go fix -diff ./...
   ```
2. Run unit tests with the race detector enabled:
   ```bash
   go test -race -v ./...
   ```
3. Run allocation/performance benchmarks for hot-path packages (e.g., `RingBuffer`, tray painter) when modified:
   ```bash
   go test -bench=. -benchmem ./internal/...
   ```
4. Verify both host build (macOS preview) and Windows single-binary cross-compilation:
   ```bash
   go build ./...
   GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
   ```
5. **Hard Stop Rule**: Never mark a task complete if builds fail, `go fix -diff` flags outdated idioms, tests fail, or new logic lacks test coverage.

---

## 2. Modern Go Standards & References

All Go code MUST follow up-to-date, idiomatic Go conventions matching the active toolchain declared in [`go.mod`](go.mod). Do **not** hardcode outdated idioms or fall back to deprecated patterns from stale model training data.

Whenever writing, refactoring, or reviewing Go code, consult the following authoritative references:

1. **Global Go Skills (`~/.agents/skills/`)**:
   - **`golang-how-to`**: Orchestrator skill — consult first to load the right domain-specific guidelines (`golang-code-style`, `golang-naming`, `golang-structs-interfaces`, `golang-concurrency`, `golang-context`, `golang-error-handling`, `golang-safety`, `golang-performance`, `golang-benchmark`, `golang-testing`, `golang-lint`, `golang-project-layout`).
   - **`golang-modernize`**: Reference for replacing legacy boilerplate and deprecated APIs with current Go language features, standard-library packages, and modern testing patterns.
2. **Modern Go Guidelines CLI (`use-modern-go` skill)**:
   - Run the `use-modern-go` skill tool (`list` / `explain`) against target files or [`go.mod`](go.mod) to verify the latest language and standard-library idioms supported by the current toolchain.
3. **Official Go Style Guides & Toolchain Analyzers**:
   - [Effective Go](https://go.dev/doc/effective_go), [Go Wiki: Code Review Comments](https://go.dev/wiki/CodeReviewComments), [Google Go Style Guide](https://google.github.io/styleguide/go/), and official [Go Release Notes](https://go.dev/doc/devel/release).
   - Built-in analyzers and linters: `go vet ./...`, `go fix -diff ./...`, `gopls` diagnostics, and `golangci-lint`.
4. **Project Design References**:
   - [`README.md`](README.md) and local `docs/architecture.md` (located in the primary checkout; gitignored for local reference).

---

## 3. Worktree Isolation via `herdr`

**Never develop features, bug fixes, or refactors directly on `main`.** Every development task MUST run inside a dedicated Git worktree managed by `herdr`.

### Worktree Protocol
1. **Baseline Check**: Ensure `main` has at least an initial commit (`HEAD`) before creating the first worktree.
2. **Inspect Existing Worktrees**:
   ```bash
   herdr worktree list
   ```
3. **Create a Dedicated Task Worktree**:
   ```bash
   herdr worktree create \
     --cwd /Users/lee/Projects/murmur \
     --branch <type>/<short-slug> \
     --base main \
     --label "<concise-task-title>"
   ```
   Use standard branch prefixes:
   - `feat/<slug>` — New capabilities or UI modules
   - `fix/<slug>` — Bug fixes or platform compatibility patches
   - `refactor/<slug>` — Internal restructuring without behavior change
   - `perf/<slug>` — Memory, CPU, or zero-allocation optimizations
   - `docs/<slug>` / `chore/<slug>` — Documentation, build tooling, or configuration
4. **Scoped Execution**: Perform all file edits, builds, test runs, commits, and code reviews strictly inside the assigned worktree directory.
5. **Post-Merge Cleanup**: Only after tests pass, multi-model code review is resolved, and the branch is merged into `main`, clean up the worktree via `herdr worktree remove`.

---

## 4. Commit Hygiene: Semantic & Atomic Commits

All Git history MUST remain clean, bisectable, and easy to review. Avoid monolithic "WIP" or multi-feature dump commits.

### Semantic Commit Messages (Conventional Commits)
Every commit message MUST follow the [Conventional Commits](https://www.conventionalcommits.org/) specification:
```text
<type>(<scope>): <concise imperative summary>

[optional body explaining WHY the change was made and key trade-offs]
```
- **Allowed `<type>` values**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci`, `chore`.
- **Recommended `<scope>` values**: `collector`, `tray`, `ui`, `panel`, `widget`, `platform`, `config`, `cmd` (omit scope for repo-wide config/docs).
- **Formatting rules**: Use imperative mood (`add`, `fix`, `avoid`, not `added` or `fixes`), keep the subject line `<= 72` characters, lowercase the summary start, and omit trailing periods.
- **Examples**:
  - `feat(collector): add zero-allocation fixed-capacity RingBuffer`
  - `perf(tray): skip PNG encoding when quantized icon signature matches`
  - `fix(platform): keep top-level window owner for Win11 24H2 Acrylic backdrop`

### Atomic, Small-Grained Commits
1. **Single Logical Concern**: Each commit MUST represent one cohesive, self-contained logical change. Never mix refactors, formatting/modernization sweeps, dependency updates, and feature logic in the same commit.
2. **Split Large Changes**: Decompose non-trivial tasks into a sequence of small, reviewable commits (e.g., Step 1: types & ring buffer + unit tests → Step 2: sampler scheduling + tests → Step 3: UI/tray integration).
3. **Bisect-Safe History**: Every individual commit MUST compile cleanly and keep existing tests passing so `git bisect` and per-commit reviews remain reliable.

---

## 5. Mandatory Multi-Model Cross-Review

Single-model self-review is insufficient. Before finalizing or merging any code change, orchestrate an independent **multi-model cross-review** in read-only mode across heterogeneous AI agents to catch blind spots from multiple angles.

### Required Review Panel

Run the following three reviewers in parallel from the active worktree directory:

1. **OpenAI Codex (`codex`) — Correctness, Concurrency & Edge Cases**
   Focus: Logic bugs, data races, slice/buffer bounds, error handling, modern Go idioms, and regressions.
   ```bash
   # Against base branch (for committed changes in the worktree):
   codex review --base main "Review changes for logic bugs, concurrency/race issues, buffer bounds, modern Go idioms, and regressions against AGENTS.md and docs/architecture.md."

   # Or for uncommitted working-tree changes:
   codex review --uncommitted "Review uncommitted changes for logic bugs, concurrency/race issues, modern Go idioms, and edge cases."
   ```

2. **Grok Build (`grok-build`) — Systems Performance & Platform Engineering**
   Focus: Zero-allocation discipline, CPU/memory footprint (`< 30 MB` RSS, `0 allocs/frame`), Windows Win32/DWM (`24H2`) & macOS platform semantics, and build hygiene.
   ```bash
   grok-build agent -p --mode ask \
     "Review git diff main...HEAD (and any uncommitted changes) in this worktree. Audit zero-allocation hot paths, memory footprint, Viva main-thread safety, modern Go stdlib usage, and Windows/macOS platform edge cases. Report findings ranked by severity without modifying files."
   ```

3. **Antigravity with Claude Opus 5.5 (`agy`) — Architecture, Invariants & Maintainability**
   Focus: Architectural coherence, API boundaries, subtle state-lifecycle bugs, modern Go style compliance, security/user-mode constraints, and test completeness.
   ```bash
   agy -p --mode plan --model claude-opus-5-5-high \
     "Perform an independent architectural and code quality review of all changes relative to main. Check adherence to AGENTS.md (including modern Go standards) and docs/architecture.md, verify test adequacy, and list concrete issues by severity (P0/P1/P2)."
   ```

### Review Triage & Resolution Protocol
1. **Read-Only Isolation**: Reviewers MUST run in non-mutating modes (`codex review`, `grok-build agent --mode ask`, `agy --mode plan`) so parallel reviews never conflict on disk.
2. **Synthesize & Deduplicate**: Aggregate findings from all three models into a unified severity list:
   - **`P0 (Blocking)`**: Crashes, data races, UI-thread violations, memory leaks/hot-path heap allocations, broken Windows cross-compilation, security/UAC regressions.
   - **`P1 (Important)`**: Edge-case bugs, missing tests, outdated/deprecated Go patterns, boundary inaccuracies, architectural drift.
   - **`P2 (Advisory)`**: Naming, readability, minor idiomatic Go improvements.
3. **Fix & Re-Verify**: Address all `P0` and `P1` findings, re-run the full Phase 3 test suite (`go vet`, `go fix -diff`, `go test -race`, cross-build), and re-run targeted review if substantial code changed.
4. **Report**: Include a concise summary of the cross-model review findings and how they were resolved when presenting the completed work.

---

## 6. Definition of Done Checklist

Before declaring any development task complete, verify every item below:

- [ ] **Worktree**: Task was developed in an isolated `herdr` worktree (`<type>/<slug>`), not directly on `main`.
- [ ] **Design**: Requirements and technical design were documented and aligned prior to coding.
- [ ] **Modern Go & Architecture**: Implementation follows modern Go conventions (`go fix -diff ./...` is clean) and honors main-thread UI rules, `0 allocs` hot paths, and `CGO_ENABLED=0` user-mode constraints.
- [ ] **Tests & Builds**: `go vet ./...`, `go fix -diff ./...`, `go test -race ./...`, host build, and `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...` all pass.
- [ ] **Semantic & Atomic Commits**: Changes are split into small, single-purpose, buildable commits with Conventional Commit messages (`<type>(<scope>): <summary>`).
- [ ] **Multi-Model Review**: Cross-reviews via `codex`, `grok-build`, and `agy` (`claude-opus-5-5-high`) were executed, and all `P0`/`P1` issues are resolved.
