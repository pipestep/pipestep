# AGENTS.md

Go library (`github.com/clui/clui`) that wraps step pipelines in a Bubble Tea TUI with a console fallback. The entire library lives in the root package `clui`; `examples/{pipeline,console,cobra,handle}` are separate `main` packages. `docs/ARCHITECTURE.md` has the full module map.

## Commands

- Full test suite: `go test ./...` — fast (~0.3s), no external services. Single test: `go test -run TestName ./...`.
- Examples (interactive verification, need a terminal): `go run ./examples/pipeline`, `go run ./examples/console`, `go run ./examples/cobra`, `go run ./examples/handle` (handle runs headless).
- Format with `gofmt` / `goimports`. CI (`.github/workflows/ci.yml`) runs a gofmt check, `go vet`, `go test ./...`, and conventional-commit validation — that is the same verification bar locally. There is no lint config or Makefile.
- `go.mod` requires Go 1.26.0 (bumped by the Charm v2 stack). When sandboxed/offline, set `GOTOOLCHAIN=local` (and `GOMODCACHE`/`GOCACHE` if needed).

## Gotchas

- Charm deps live on the `charm.land/*` domain with major-version paths (e.g. `charm.land/bubbletea/v2`). The `github.com/charmbracelet/*` equivalents fail to resolve for v2 releases — `go get charm.land/...` instead.
- `capture.go` redirects `os.Stdout`/`os.Stderr` process-wide under a global mutex for the duration of each task run. This serializes output capture and can fight Bubble Tea rendering — do not add alternative stdout/stderr redirection or concurrent capture without coordinating with the TUI.
- No global mutable state remains: the legacy `SetRunner`/`SetDefaultPrompter` globals are gone. `NewRunner(defaults...)` returns an injectable `Runner` value. Do not add package-level mutable state.
- `StepRetries(n)` means **n total attempts** (min 1), not n extra retries; attempts are normalized to ≥1 in `NewStep`/`toTaskSpec`.
- Steps share data through a result store keyed by `TaskKey`; a downstream step only starts once every key in its needs list is present. Prefer typed keys (`NewKey[T]`, `key.Set`, `key.MustFromStep`) over raw string keys.
- Tests only exercise console mode (`WithTUI(false)`); TUI behavior is not covered by tests — verify manually with the examples. `go test -race` needs a C compiler (gcc), which is not installed in this environment.
- This working copy IS a git repository. Baseline: tag `baseline-pre-rewrite` (pre-refactor snapshot; a plain copy also exists at `X:\git\clui-backup-20261215`). Target design lives in `docs/DESIGN.md`.
- One validation regime: every run goes through `Pipeline.Plan` graph validation (dangling keys with did-you-mean, cycles, duplicate producers, duplicate IDs — fail fast before work starts). The legacy lenient path (`RunSteps`/`RunTasksUI`/string keys/`TaskSpec`) was removed in the lean rewrite; do not reintroduce unvalidated entry points.
- The engine publishes domain `Event`s over an `eventBus`; the TUI consumes them through the `forwardEvents` bridge that translates to `tea.Msg` values. Keep `model.go`'s message vocabulary (`taskStartedMsg`, ...) stable — `model_v2_smoke_test.go` drives it directly.
- `Handle.Events()` is a best-effort tap: subscribers that fall behind have events dropped by design. Never block the run loop on a subscriber.

## Conventions

- One public API layer: `Step`/`Pipeline`/`QuestionSpec` are the only way to declare work. The engine-facing `taskSpec` (`task.go`) is private by design — do not export it or add struct-literal construction paths; `NewStep` + options is the single construction path.
- New features must respect execution hints: step groups (one task per group at a time in parallel mode), retries, and continue-on-error.
- Small functions, explicit errors. When changing behavior, add or update tests (`steps_test.go`, `plan_test.go`, `handle_test.go`, `cobra_test.go` are the references) and keep `README.md` and examples aligned with the API.
- PRs: keep them focused; include screenshots/GIFs for TUI changes (see `CONTRIBUTING.md`).
- Releases are automated by semantic-release from conventional commits (`.releaserc`; see `docs/RELEASING.md`). Branch model (pf-style): `dev` = integration — pushes publish `vX.Y.Z-dev.N` pre-releases; `main` = stable — a `dev`→`main` merge publishes `vX.Y.Z`. Commit/PR titles must follow Conventional Commits (`scripts/check-commits.sh` is the checker); never create `v*` tags manually. There is no in-repo CHANGELOG.md — GitHub Releases carry the generated notes. `package.json`/`package-lock.json` are release tooling only (semantic-release + commitizen), not npm dependencies of the Go module — the `"version": "local"` field is intentional; git tags are the source of truth for versions.