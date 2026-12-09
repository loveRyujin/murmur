# AGENTS.md — Engineering & Agent Workflow Standard

This document defines mandatory engineering and workflow standards for all AI coding agents operating in this repository.

---

## 1. Workflow: Design, Implement, Verify

1. **Design First**: Read repository documentation (`README.md`, architecture/design notes) and align on a concise scope and technical design (user-visible behavior, affected areas, edge cases, test plan) before modifying code. Ask targeted questions when requirements are ambiguous.
2. **Implement Within Scope**: Follow current idiomatic conventions for the repository's language and toolchain. Consult installed language skills, official style guides, static analyzers, and linters rather than relying on outdated patterns.
3. **Verify Before Finishing**: Run the project's verification checks, static analyzers, linters, tests, and builds (e.g., via `Makefile` or CI commands) before concluding a task. Never finish with failing builds, unresolved lint issues, or untested new logic.
4. **Pure Documentation PRs**: Changes limited strictly to documentation (no code, build, dependency, or CI/workflow edits) may skip full code build/test suites and instead verify clean formatting/whitespace (`git diff --check`) and valid links.

---

## 2. Worktree, Herdr & PR Discipline

- **Never Develop on `main`**: Perform every feature, fix, refactor, performance, or docs task inside an isolated Git worktree (`<type>/<slug>` under `~/.herdr/worktrees/<repo>/<type>-<slug>`) opened in a dedicated Herdr space (`herdr-app` / `herdr-core`).
- **Branch Prefixes**: Use `feat/`, `fix/`, `refactor/`, `perf/`, `docs/`, or `chore/`.
- **Coordinator vs. Worker**:
  - The root coordinator session on `main` only plans, dispatches visible interactive worker and reviewer panes inside the task's Herdr space, synthesizes reviews, and merges.
  - Assigned workers and reviewers stay strictly scoped to their worktree and MUST NOT spawn subagents.
- **Remote GitHub PR Merge & Cleanup**:
  - Never merge locally into `main`. Always push the verified branch, open a GitHub PR (`gh pr create`), wait for CI green, and merge remotely (`gh pr merge --merge --delete-branch`).
  - Fast-forward local `main` (`git pull --ff-only`), then remove the Herdr space, worktree, and local branch.

---

## 3. Commits

- **Conventional Commits**: Format every subject as `<type>(<scope>): <imperative summary>` (omit scope for repo-wide changes), `<= 72` characters, imperative mood, lowercase start, and no trailing period.
- **Allowed Types**: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci`, `chore`.
- **Atomic & Bisect-Safe**: Keep each commit single-purpose and self-contained—do not mix refactors, formatting sweeps, dependency bumps, and feature logic. Every commit must build cleanly and pass tests.

---

## 4. Tiered Code Review

Every change must be reviewed before merge. The user may explicitly override the review tier in either direction.

### Tier 1 — Self-Review (Simple / Low-Risk)

- **Method**: Perform a direct line-by-line diff review (`git diff main...HEAD`), verify invariants, run all applicable checks, and record the outcome in the PR.
- **Eligible**: Pure docs, version bumps, minor config/Dependabot/linter tweaks, copy/UI polish, and small localized fixes or refactors.
- **Disqualifiers**: Escalate to Tier 2 if the change introduces concurrency, hot-path performance, OS/platform/CGO, CI/release workflow, security, or multi-package risk.

### Tier 2 — 3-Model Cross-Review (Non-Trivial / High-Risk)

- **Required For**: New features, multi-package or architectural changes, concurrency/state machines, performance hot paths, OS/platform/CGO code, CI/release workflow logic or permissions, security-sensitive changes, or when requested by the user.
- **Parallel Read-Only Panel**: Dispatch 3 independent reviewers in read-only mode in parallel split panes inside the active Herdr worktree space (so parallel runs never conflict on disk):
  1. **OpenAI Codex** (`codex/gpt-6.2-sol`, `high`; fallback: `grok-build` `gpt-5.3-codex-high`) — correctness, concurrency, edge cases, regressions.
  2. **Grok Build** (`grok-4.7-high`) — performance, resource footprint, platform semantics, build hygiene.
  3. **Claude Opus** (`agy` `claude-opus-5-5-high`; fallback: `grok-build` `claude-opus-5-thinking-high`) — architecture, invariants, maintainability, security, test adequacy.
- **Triage & Resolution**:
  - Consolidate findings into `P0` (blocking), `P1` (important), and `P2` (advisory).
  - Resolve all `P0`/`P1` findings, re-verify before merge, and summarize resolutions in the PR.
  - **Timeout Rule**: If one reviewer stalls `>3` minutes, retry once; if still unresponsive, proceed with the 2 completed reviewers and note the timeout in the PR.

---

## 5. Definition of Done

- [ ] **Worktree**: Developed in an isolated Git worktree (`<type>/<slug>`) inside a Herdr space, never directly on `main`.
- [ ] **Design**: Scope and technical design aligned prior to modifying code.
- [ ] **Verification**: Applicable verification checks, linters, tests, and builds pass (or diff/link checks for pure docs).
- [ ] **Commits**: Atomic, single-purpose, bisect-safe Conventional Commits.
- [ ] **Review**: Required review tier completed (Tier 1 self-review or Tier 2 3-model cross-review with all `P0`/`P1` resolved).
- [ ] **PR & Cleanup**: Remote GitHub PR merged (`gh pr merge --merge --delete-branch`), local `main` fast-forwarded (`git pull --ff-only`), and Herdr space, worktree, and local branch removed.
