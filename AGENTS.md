# AGENTS.md

Go library (`github.com/clui/clui`) that wraps task pipelines in a Bubble Tea TUI with a console fallback. The entire library lives in the root package `clui`; `examples/{pipeline,console,cobra}` are separate `main` packages. `ARCHITECTURE.md` has the full module map.

## Commands

- Full test suite: `go test ./...` — fast (~0.3s), no external services. Single test: `go test -run TestName ./...`.
- Examples (interactive verification, need a terminal): `go run ./examples/pipeline`, `go run ./examples/console`, `go run ./examples/cobra`.
- Format with `gofmt` / `goimports`. There is no lint config, Makefile, or CI in the repo — `go test ./...` plus formatting is the whole verification bar.
- `go.mod` requires Go 1.26.0 (bumped by the Charm v2 stack). When sandboxed/offline, set `GOTOOLCHAIN=local` (and `GOMODCACHE`/`GOCACHE` if needed).

## Gotchas

- Charm deps live on the `charm.land/*` domain with major-version paths (e.g. `charm.land/bubbletea/v2`). The `github.com/charmbracelet/*` equivalents fail to resolve for v2 releases — `go get charm.land/...` instead.
- `capture.go` redirects `os.Stdout`/`os.Stderr` process-wide under a global mutex for the duration of each task run. This serializes output capture and can fight Bubble Tea rendering — do not add alternative stdout/stderr redirection or concurrent capture without coordinating with the TUI.
- Global mutable state: `SetRunner` and `SetDefaultPrompter` mutate process globals. `SetRunner` returns a restore function — call it after tests. Cobra helpers (`cobra.go`) consult the global runner, so tests can inject a fake runner instead of spinning up the UI.
- `StepRetries(n)` means **n total attempts** (min 1), not n extra retries; `validateSpecs` normalizes `MaxAttempts < 1` to 1.
- Steps share data through a result store keyed by `TaskKey`; a downstream step only starts once every key in its `Consumes` list is present. Prefer typed keys (`NewKey[T]`, `key.Set`, `key.MustFromStep`) over raw string keys.
- Tests only exercise console mode (`WithTUI(false)`); TUI behavior is not covered by tests — verify manually with the examples. `go test -race` needs a C compiler (gcc), which is not installed in this environment.
- This working copy IS a git repository. Baseline: tag `baseline-pre-rewrite` (pre-refactor snapshot; a plain copy also exists at `X:\git\clui-backup-20261215`). Target design lives in `DESIGN.md`.
- Two validation regimes: the new `Pipeline.Start`/`Plan` path validates the graph strictly (dangling keys, cycles, duplicate producers — fail fast); the legacy path (`Run`/`RunSteps`/`RunTasksUI`) keeps the old light `validateSpecs` only. Do not add graph validation to the legacy path — existing callers rely on its behavior.
- The engine publishes domain `Event`s over an `eventBus`; the TUI consumes them through the `forwardEvents` bridge that translates to `tea.Msg` values. Keep `model.go`'s message vocabulary (`taskStartedMsg`, ...) stable — `model_v2_smoke_test.go` drives it directly.
- `Handle.Events()` is a best-effort tap: subscribers that fall behind have events dropped by design. Never block the run loop on a subscriber.

## Conventions

- Two API layers: high-level `Step`/`Pipeline` (`steps.go`, `pipeline.go`) over low-level `TaskSpec`/`TaskRunner` (`task.go`). Questions are `QuestionSpec`s wrapped via `StepQuestion`/`QuestionTask`. Keep new surface area on the high-level layer unless low-level control is needed.
- New features must respect execution hints: step groups (one task per group at a time in parallel mode), retries, and continue-on-error.
- Small functions, explicit errors. When changing behavior, add or update tests (`steps_test.go` is the reference) and keep `README.md` and examples aligned with the API.
- PRs: keep them focused; include screenshots/GIFs for TUI changes (see `CONTRIBUTING.md`).