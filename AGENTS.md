# AGENTS.md — Engineering & Agent Workflow Guidelines

This document defines mandatory engineering standards and execution protocols for all AI coding agents operating in the **Murmur** repository (`Go` + `Viva` lightweight system status monitor). Every agent session MUST read and strictly follow these rules before making changes.

---

## 1. Core Workflow: Design First, Code Second, Verify Always

**Never jump straight into writing or modifying application code.** Every task must progress sequentially through three gated phases (for eligible pure documentation changes, see [Docs-Only Fast Track](#docs-only-fast-track)):

### Phase 1: Requirements Analysis & Technical Design
1. **Understand Context**: Read [`README.md`](README.md) and local reference docs under `docs/architecture.md` (note: `docs/` is gitignored for local reference; read from the primary checkout if running inside a Git worktree) to align with Murmur's module boundaries, threading model, and strict resource budgets.
2. **Clarify & Specify**: Before touching source files, produce a concise requirements & technical design summary covering:
   - Scope, user-visible behavior, and non-goals.
   - Affected packages (`cmd/murmur`, `internal/model`, `internal/collector`, `internal/tray`, `internal/ui`, `internal/platform`, `internal/config`).
   - Data structures, concurrency/wakeup paths, edge cases, and failure modes.
   - Test strategy (unit tests, race checks, zero-allocation benchmarks, cross-compilation checks).
3. **Design Gate**: Confirm alignment with the user (or verify explicit sign-off on an approved plan) before entering implementation. If requirements are ambiguous, ask targeted questions first instead of guessing.

### Phase 2: Implementation
Implement changes strictly within the approved design scope while respecting project-wide architectural invariants and modern Go conventions (see [Section 2](#2-modern-go-standards--references)):
- **UI Thread Discipline**: All Viva window operations and UI model reads/writes MUST execute on the main UI thread. Periodic 1 Hz sampler updates hand off via zero-allocation `SnapshotMailbox` (`Publish` + `Invalidator.Invalidate()` + `OnWake` `Consume`), while low-frequency control actions use `Invalidator.Post` (never capture ~720 B `Snapshot` values inside per-tick `Invalidator.Post` closures).
- **Zero-Allocation Hot Paths**: Per-second sampling consumers and chart/tray redraw paths MUST avoid heap allocations (`0 allocs/op` on steady-state render paths) and skip redundant updates when visual state is unchanged.
- **Pure Go & Build-Tag Isolation**: Keep `CGO_ENABLED=0` compatibility intact. Isolate OS-specific syscalls behind explicit build tags (`//go:build windows`, `//go:build darwin`) under `internal/platform`.

### Phase 3: Automated Testing & Build Verification
Code is **not** considered implemented until static checks, modernizer checks, linters, and tests are written and passing (`make check` and `make lint`):
1. Run static analysis, Go modernizer verification (must produce an empty diff), Viva vet, and `golangci-lint`:
   ```bash
   go vet ./...
   go fix -diff ./...
   go tool viva vet ./...
   make lint
   ```
2. Run unit tests with the race detector enabled on macOS/Linux (`make check` runs `go test -race` on macOS/Linux and defaults to `CGO_ENABLED=0` without `-race` on Windows, matching CI unless `CGO_ENABLED=1 TEST_FLAGS="-race -v"` is passed; note Viva's macOS Cocoa backend requires CGO for packages importing `viva/app` or `viva/ui`, while Windows targets remain 100% `CGO_ENABLED=0`):
   ```bash
   go test -race -v ./...
   CGO_ENABLED=0 go test ./internal/model/... ./internal/config/... ./internal/collector/... ./internal/ui/theme/... ./internal/platform/...
   ```
3. Run allocation/performance benchmarks for hot-path packages (e.g., `SnapshotMailbox`, `RingBuffer`, tray painter) when modified:
   ```bash
   go test -bench=. -benchmem ./internal/...
   ```
4. Verify both host build (macOS preview) and Windows single-binary cross-compilation:
   ```bash
   go build ./...
   GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...
   ```
5. **Hard Stop Rule**: Never mark a task complete if builds fail, `go fix -diff` flags outdated idioms, linters or tests fail, or new logic lacks test coverage.

### Docs-Only Fast Track
Pure documentation updates may use this streamlined path instead of running the full Go build/test pipeline and 3-model review panel:
- **Strict Eligibility**: Applies ONLY when every modified, added, renamed, or deleted file is pure documentation (`**.md`, `LICENSE` — note `LICENSE` must remain present because `release.yml` packages it) or README-only preview images (`assets/tray-*.png`), with zero changes to `*.go`, `go.mod`, `go.sum`, `Makefile`, `viva.toml`, `assets/icon.png`, or `.github/**` (including `.github/**/*.md`).
- **What Stays Mandatory**: Isolated Herdr worktree (`docs/<slug>`), Conventional Commits (`docs: ...`), and remote GitHub PR merge (`gh pr create` → `gh pr merge --merge --delete-branch` → `git pull --ff-only` → worktree/space cleanup).
- **What Is Streamlined**:
  - Skip `make check`, `make lint`, `make bench`, and cross-compilation; instead verify formatting and links (`git diff --check`, relative path verification, and `ste_check.py` (from the `ste80-humanizer` skill, when installed) when STE80 style is requested).
  - Skip the 3-model parallel split-pane cross-review; the coordinator performs direct diff, factual, and link verification (or dispatches at most 1 reviewer if the user explicitly asks).
- **CI Note**: [`.github/workflows/ci.yml`](.github/workflows/ci.yml) ignores `**.md` and `LICENSE` (so `assets/tray-*.png`-only PRs still run remote CI while skipping local Go gates, and `.github/**` edits — including `.github/**/*.md` — do not qualify for the local fast track). If branch protection required checks are ever enabled on `main`, replace workflow-level `paths-ignore` with a path-filter job so PR checks do not remain pending.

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
   - Built-in analyzers and linters: `go vet ./...`, `go fix -diff ./...`, `go tool viva vet ./...`, `gopls` diagnostics, and `golangci-lint`.
4. **Project Design References**:
   - [`README.md`](README.md) and local `docs/architecture.md` (located in the primary checkout; gitignored for local reference).

---

## 3. Worktree Isolation & Multi-Agent Orchestration via Herdr

**Never develop features, bug fixes, or refactors directly on `main`.** Every development task MUST run inside a dedicated Git worktree managed in Herdr.

### Coordinator vs. Worker Topology
- **Root Coordinator Session (`main`)**: The root coordinator session ONLY plans, orchestrates task graphs, synthesizes reviews, and merges verified branches into `main`. It MUST NOT edit feature code directly on `main` or spawn hidden background subagents.
- **Interactive Pane Dispatch (`herdr-app` + `herdr-core`)**: All worker and reviewer sessions MUST be dispatched by the coordinator as visible, interactive agents inside panes/tabs of their dedicated Herdr worktree space using `herdr-app` (layout/spaces/panes) and `herdr-core` (messaging, readiness, waiting, and reading output). Assigned worker/reviewer agents MUST NOT spawn subagents of their own.

### Worktree & Dispatch Protocol
1. **Baseline Check**: Ensure `main` has at least an initial commit (`HEAD`) before creating the first worktree.
2. **Inspect Existing Worktrees, Spaces & Terminals**:
   ```bash
   git -C <repo-root> worktree list
   herdr-app ls
   herdr-core ls --table
   ```
3. **Create a Dedicated Task Worktree & Interactive Worker Pane**:
   Checkouts live under `~/.herdr/worktrees/murmur/<type>-<short-slug>` (replace `/` with `-` in the folder slug, and omit `--name` on `space.new` so the Herdr sidebar nests it under `murmur`):
   ```bash
   mkdir -p ~/.herdr/worktrees/murmur
   git -C <repo-root> worktree add \
     -b <type>/<short-slug> \
     ~/.herdr/worktrees/murmur/<type>-<short-slug> \
     main
   herdr-app do space.new \
     --folder ~/.herdr/worktrees/murmur/<type>-<short-slug> \
     --focus false
   herdr-core run --bg \
     --name <worker-name> \
     --cwd ~/.herdr/worktrees/murmur/<type>-<short-slug> \
     --label herdr.space=<space-id> \
     agy --model gemini-4-neon-high --mode auto --dangerously-skip-permissions \
       -i="<scoped assignment; do not spawn subagents; report via herdr-core send <coordinator-id>>"
   ```
   Monitor and steer interactive worker/reviewer terminals via `herdr-core`:
   ```bash
   herdr-core wait <terminal-id>
   herdr-core read --lines 100 <terminal-id>
   herdr-core send <terminal-id> "<follow-up instructions>"
   ```
   Use standard branch prefixes:
   - `feat/<slug>` — New capabilities or UI modules
   - `fix/<slug>` — Bug fixes or platform compatibility patches
   - `refactor/<slug>` — Internal restructuring without behavior change
   - `perf/<slug>` — Memory, CPU, or zero-allocation optimizations
   - `docs/<slug>` / `chore/<slug>` — Documentation, build tooling, or configuration
4. **Scoped Execution**: Perform all file edits, builds, test runs, commits, and code reviews strictly inside the assigned worktree directory.
5. **Remote GitHub PR Merge & Post-Merge Cleanup (NEVER Merge Locally to `main`)**:
   All merges into `main` MUST go through a GitHub Pull Request so every change has an auditable remote review and merge record:
   ```bash
   # 1. Push the verified branch from the worktree:
   git -C ~/.herdr/worktrees/murmur/<type>-<short-slug> push -u origin <type>/<short-slug>

   # 2. Open a Pull Request summarizing scope, test/bench gates, and review resolution (self-review or 3-model review):
   gh pr create --base main --head <type>/<short-slug> --title "<type>(<scope>): <summary>" --body "..."

   # 3. Merge remotely on GitHub preserving atomic commits and deleting the remote branch:
   gh pr merge --merge --delete-branch

   # 4. Fast-forward local main (never local merge + push to main):
   git -C <repo-root> pull --ff-only origin main

   # 5. Reclaim the Herdr space, worker/reviewer terminals, worktree, and local branch:
   herdr-app do space.close --id <space-id> --confirmed true
   git -C <repo-root> worktree remove ~/.herdr/worktrees/murmur/<type>-<short-slug>
   git -C <repo-root> branch -d <type>/<short-slug>
   ```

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
- **Recommended `<scope>` values**: `model`, `collector`, `tray`, `ui`, `panel`, `widget`, `platform`, `config`, `cmd` (omit scope for repo-wide config/docs).
- **Formatting rules**: Use imperative mood (`add`, `fix`, `avoid`, not `added` or `fixes`), keep the subject line `<= 72` characters, lowercase the summary start, and omit trailing periods.
- **Examples**:
  - `feat(collector): add zero-allocation fixed-capacity RingBuffer`
  - `perf(tray): skip PNG encoding when quantized icon signature matches`
  - `fix(platform): keep top-level window owner for Win11 24H2 Acrylic backdrop`

### Atomic, Small-Grained Commits
1. **Single Logical Concern**: Each commit MUST represent one cohesive, self-contained logical change. Never mix refactors, formatting/modernization sweeps, dependency updates, and feature logic in the same commit.
2. **Split Large Changes**: Decompose non-trivial tasks into a sequence of small, reviewable commits (e.g., Step 1: types & ring buffer + unit tests → Step 2: sampler scheduling + tests → Step 3: UI/tray integration).
3. **Bisect-Safe History**: Every individual commit MUST pass `go mod tidy -diff`, compile cleanly, and keep tests passing so `git bisect` and per-commit reviews remain reliable.

---

## 5. Code Review: Self-Review vs. Multi-Model Cross-Review

Every change MUST be reviewed before opening or merging a Pull Request, using one of two review tiers based on scope and risk. Users may always explicitly override the review tier in either direction (for example, requesting a 3-model cross-review for a small edit, or approving self-review for a scoped change).

### Tier 1 — Self-Review (Simple / Low-Risk Changes)

For small, localized, low-risk changes, the coordinator or worker performs a direct self-review (inspecting the full diff, verifying architectural invariants, and running all applicable verification checks) without dispatching external review panes.

- **Eligible Changes**:
  - Pure documentation updates under [Docs-Only Fast Track](#docs-only-fast-track).
  - Version bumps in `viva.toml`.
  - Minor config, Dependabot (`.github/dependabot.yml`), or linter tweaks.
  - Copy/i18n fixes and minor UI layout polish.
  - Simple, well-tested single-package fixes or refactors.
- **Disqualifiers (Must Escalate to Tier 2)**: Self-review is NOT allowed if the change touches concurrency/threading/mailbox paths, `0 allocs/op` hot paths, OS-specific `internal/platform` syscalls or CGO boundaries, CI/release workflow logic or permissions (`.github/workflows/**`), security-sensitive code, or multi-package architecture.
- **Self-Review Requirements**: Inspect `git diff main...HEAD` line by line, verify all applicable Phase 3 gates (`make check`, `make lint`, or Docs-Only Fast Track checks), and record the self-review outcome in the PR summary.

### Tier 2 — Mandatory 3-Model Cross-Review (Non-Trivial / High-Risk Changes)

For non-trivial or high-risk changes, single-model self-review is insufficient. Before finalizing or merging the change, the root coordinator MUST orchestrate an independent **3-model cross-review** in read-only mode across heterogeneous AI agents inside the active Herdr worktree space panes (`herdr-app do pane.split` / `tab.new` + `herdr-core`) to catch blind spots from multiple angles.

- **Required When Touching Any Of**:
  - New features or multi-package/architectural changes.
  - Concurrency, `SnapshotMailbox`, or coordinator state machines.
  - `0 allocs/op` hot paths (sampling consumers, ring buffers, chart/tray redraw paths).
  - `internal/platform` Win32/macOS/CGO code.
  - Non-trivial `.github/workflows/**` or `Makefile` changes.
  - Security-sensitive changes (permissions, credentials, UAC/user-mode boundaries).
  - Any change where the user explicitly requests a multi-model cross-review.

#### Required Review Panel (Visible In-Workspace Split Panes)

Dispatch the following three heterogeneous reviewers in parallel inside **split panes of the active Herdr worktree space** (`herdr-app do pane.split` beside the worker pane so all reviewers are live and watchable without floating overlays):

1. **OpenAI Codex (`codex/gpt-6.2-sol`, `high`) — Correctness, Concurrency & Edge Cases**
   Focus: Logic bugs, data races, slice/buffer bounds, error handling, modern Go idioms, and regressions. Always use **`codex/gpt-6.2-sol`** with `high` reasoning (do NOT use `astra`). If ChatGPT quota is exhausted, fall back to `grok-build agent -p --trust --mode ask --model gpt-5.3-codex-high`.
   ```bash
   # Against base branch (for committed changes in the worktree):
   codex review --base main -c model="codex/gpt-6.2-sol" -c model_reasoning_effort="high"

   # Fallback if Codex CLI quota is temporarily reached:
   grok-build agent -p --trust --mode ask --model gpt-5.3-codex-high \
     "Review git diff main...HEAD in this worktree for logic bugs, concurrency/race issues, edge cases, and regressions. Report by severity (P0/P1/P2) without modifying files."
   ```

2. **Grok Build (`grok-4.7-high`) — Systems Performance & Platform Engineering**
   Focus: Zero-allocation discipline, CPU/memory footprint (`< 30 MB` RSS, `0 allocs/frame`), Windows Win32/DWM (`24H2`) & macOS platform semantics, and build hygiene.
   ```bash
   grok-build agent -p --trust --mode ask --model grok-4.7-high \
     "Review git diff main...HEAD (and any uncommitted changes) in this worktree. Audit zero-allocation hot paths, memory footprint, Viva main-thread safety, modern Go stdlib usage, and Windows/macOS platform edge cases. Report findings ranked by severity without modifying files."
   ```

3. **Claude Opus (`claude-opus-5-5-high` via `agy`, fallback `claude-opus-5-thinking-high` via `grok-build`) — Architecture, Invariants & Maintainability**
   Focus: Architectural coherence, API boundaries, subtle state-lifecycle bugs, modern Go style compliance, security/user-mode constraints, and test completeness.
   ```bash
   agy --mode plan --model claude-opus-5-5-high \
     -p="Perform an independent architectural and code quality review of all changes relative to main. Check adherence to AGENTS.md (including modern Go standards) and docs/architecture.md, verify test adequacy, and list concrete issues by severity (P0/P1/P2)."

   # Fallback if agy third-party Opus quota is exhausted:
   grok-build agent -p --trust --mode ask --model claude-opus-5-thinking-high \
     "Perform an independent architectural and code quality review of git diff main...HEAD. Check adherence to AGENTS.md and docs/architecture.md, verify test adequacy, and list concrete issues by severity (P0/P1/P2) without modifying files."
   ```

#### Review Triage & Resolution Protocol
1. **Read-Only Isolation**: Reviewers MUST run in non-mutating modes (`codex review --base main`, `grok-build agent -p --trust --mode ask ...`, `agy --mode plan --model claude-opus-5-5-high -p=...`) so parallel reviews never conflict on disk.
2. **Upstream Timeout Resilience**: If a reviewer's upstream API produces no output for >3 minutes, cancel and retry once (capped at 2 minutes of no output); if it remains unresponsive, proceed with the remaining 2 completed heterogeneous reviewers and note the upstream timeout in the PR description.
3. **Synthesize & Deduplicate**: Aggregate findings from all three models into a unified severity list:
   - **`P0 (Blocking)`**: Crashes, data races, UI-thread violations, memory leaks/hot-path heap allocations, broken Windows cross-compilation, security/UAC regressions.
   - **`P1 (Important)`**: Edge-case bugs, missing tests, outdated/deprecated Go patterns, boundary inaccuracies, architectural drift.
   - **`P2 (Advisory)`**: Naming, readability, minor idiomatic Go improvements.
4. **Fix & Re-Verify**: Dispatch follow-up fixes to the worktree's worker session to address all `P0` and `P1` findings, re-run the full Phase 3 test suite (`make check`, `make lint`, `make bench`), and re-run targeted review if substantial code changed.
5. **Report**: Include a concise summary of the cross-model review findings and how they were resolved when presenting the completed work.

---

## 6. Definition of Done Checklist

Before declaring any development task complete, verify every item below (eligible pure documentation PRs may apply the streamlined verification and review rules in [Docs-Only Fast Track](#docs-only-fast-track)):

- [ ] **Worktree**: Task was developed in an isolated Herdr worktree (`<type>/<slug>`), not directly on `main`.
- [ ] **Design**: Requirements and technical design were documented and aligned prior to coding.
- [ ] **Modern Go & Architecture**: Implementation follows modern Go conventions (`go fix -diff ./...` is clean) and honors main-thread UI rules, `0 allocs` hot paths, and `CGO_ENABLED=0` user-mode constraints.
- [ ] **Tests & Builds**: `make check` (`go vet ./...`, `go fix -diff ./...`, `go tool viva vet ./...`, `go test -race ./...` on macOS/Linux or `CGO_ENABLED=0` `go test -v ./...` on Windows matching CI unless `CGO_ENABLED=1 TEST_FLAGS="-race -v"` is passed, host build, and `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`) and `make lint` all pass (or Docs-Only Fast Track checks).
- [ ] **Semantic & Atomic Commits**: Changes are split into small, single-purpose, bisect-safe commits (`go mod tidy -diff` clean on every commit) with Conventional Commit messages (`<type>(<scope>): <summary>`).
- [ ] **Code Review**: Appropriate Section 5 review tier completed — either Tier 1 self-review (diff, invariants, and verification checks for eligible simple/low-risk changes) or Tier 2 3-model cross-review across OpenAI (`codex/gpt-6.2-sol` high), Grok (`grok-4.7-high`), and Claude Opus in Herdr worktree split panes with all `P0`/`P1` issues resolved.
- [ ] **Remote GitHub PR Merge**: Branch was pushed to `origin`, merged remotely via GitHub PR (`gh pr create` + `gh pr merge --merge --delete-branch`), local `main` fast-forwarded via `git pull --ff-only`, and the worktree + Herdr space cleaned up.
