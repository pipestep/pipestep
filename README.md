# clui

[![Go Reference](https://pkg.go.dev/badge/github.com/clui/clui.svg)](https://pkg.go.dev/github.com/clui/clui)
[![Go Report Card](https://goreportcard.com/badge/github.com/clui/clui)](https://goreportcard.com/report/github.com/clui/clui)
[![CI](https://github.com/clui/clui/actions/workflows/ci.yml/badge.svg)](https://github.com/clui/clui/actions/workflows/ci.yml)

**A small pipeline runner for polished terminal workflows.** Describe your steps, wire them with typed keys, and `clui` renders live progress (Bubble Tea TUI, with a clean console fallback), interleaves interactive questions, and fails fast on wiring mistakes.

## Why clui

- One obvious path: build a `Pipeline`, validate it with `Plan`, run it with `Start`.
- Dependency wiring is checked before anything runs — typos, cycles, and duplicate producers produce readable errors, not hangs.
- Results escape the run: read typed values afterwards through `Key.From(handle.Results())`.
- Works anywhere Go runs: delightful TUI locally, minimal console output in CI or headless environments.
- Embeds cleanly: Cobra binding, theming, injectable runner, no global state.

Try the experience straight from the module:

```bash
go run github.com/clui/clui/examples/pipeline
```

Prefer streaming logs only?

```bash
go run github.com/clui/clui/examples/console
```

---

## Quick start

```go
package main

import (
	"context"
	"fmt"

	clui "github.com/clui/clui"
)

var processedKey = clui.NewKey[string]("data.processed")

func main() {
	err := clui.Run(context.Background(), func(p *clui.Pipeline) {
		p.Step("process", func(ctx context.Context, step *clui.StepContext) error {
			step.Progress(0.25, "warming up")
			fmt.Println("doing work...")           // captured and shown per task
			processedKey.Set(step, "result")       // typed output
			return nil
		}, clui.StepTitle("Process input"))

		p.Step("report", func(ctx context.Context, step *clui.StepContext) error {
			fmt.Println("received:", processedKey.MustFromStep(step))
			return nil
		}, clui.StepTitle("Report results"), clui.StepNeeds(processedKey))
	}, clui.WithTitle("My Pipeline"))

	if err != nil {
		panic(err)
	}
}
```

`clui.Run` blocks until the pipeline finishes. Add `clui.WithTUI(false)` for console-only output. The full control surface is `Start`, below.

### Plans, handles, and results

`Start` **validates the graph before anything runs** (typos in keys, cycles, duplicate IDs fail fast with a readable error) and returns a `Handle` you can use to observe, cancel, and read the results of the run:

```go
pipeline := clui.NewPipeline()
pipeline.Step("fetch", fetch, clui.StepProvides(rawKey))
pipeline.Step("process", process, clui.StepNeeds(rawKey), clui.StepProvides(processedKey))

// Optional: inspect (or print for --dry-run style output) before executing.
plan, err := pipeline.Plan()
fmt.Print(plan.Render())

handle, err := pipeline.Start(ctx, clui.WithTitle("My Pipeline"))
if err != nil {
	return err // validation failed; nothing ran
}

// Observability is optional: Events() is a best-effort tap that closes
// when the run ends.
go func() {
	for ev := range handle.Events() {
		// e.g. feed telemetry, logs, or a custom progress reporter
		_ = ev
	}
}()

err = handle.Wait() // nil on success; otherwise one *StepError per failed step
var stepErr *clui.StepError
if errors.As(err, &stepErr) {
	log.Printf("step %q failed: %v", stepErr.ID, stepErr.Err)
}

// Results escape the run: read typed values afterwards.
processed, ok := processedKey.From(handle.Results())
```

Other handle capabilities: `handle.Cancel()` to stop the run, `handle.State()` for a live `RunSummary`, and per-step timeouts via `clui.StepTimeout(d)`.

See `go run ./examples/handle` for a complete runnable version.

### Step essentials

- Declare strongly typed keys at package level with `clui.NewKey[T]("store.token")`.
- Wire dependencies with `clui.StepNeeds(...)` / `clui.StepProvides(...)` — every consumed key must be produced by exactly one step, enforced at plan time.
- Publish outputs with `key.Set(step, value)`; read them with `key.FromStep(step)` / `key.MustFromStep(step)`.
- Report progress with `step.Progress(percent, note)` while regular `fmt.Print*` output is captured automatically per task — even in parallel mode.
- Tune execution with `clui.StepGroup("deploy")`, `clui.StepRetries(3)`, `clui.StepContinueOnError()`, and `clui.StepTimeout(d)` to serialize critical sections, retry flaky work, survive non-fatal failures, or bound slow steps.
- Reuse steps with `clui.NewStep(id, run, opts...)`.

### Pipeline helpers

- `clui.Start(ctx, build, opts...)` / `(*clui.Pipeline).Start(ctx, opts...)` — validate the graph, then execute immediately, returning a `Handle` (wait, cancel, results, events). The recommended entry point.
- `clui.Run(ctx, build, opts...)` — blocking sugar: `Start` + `Wait`.
- `(*clui.Pipeline).Plan()` — validate the graph and get a `*Plan`; `plan.Render()` prints a human-readable preview (handy for `--dry-run`).
- `clui.NewPipeline()` — assemble a pipeline ahead of time and call `Start` later.
- `(*clui.Pipeline).Step(id, run, opts...)` — append a step using the option helpers (`clui.StepTitle`, `clui.StepNeeds`, `clui.StepProvides`, `clui.StepTimeout`, ...).
- `(*clui.Pipeline).Ask(spec)` — interleave an interactive prompt alongside automated work; `clui.Confirm`, `clui.Text`, and `clui.SelectQuestion` build the common ones with typed keys.
- `clui.NewStep(id, run, opts...)` — construct reusable step definitions.
- `clui.NewRunner(defaultOpts...)` — an injectable `Runner` value with your preferred defaults (no global state).

---

## Core concepts

- **Step** — one unit of work: an ID, a `StepFunc` (`func(ctx, *StepContext) error`), and typed needs/provides keys. Build them with `Pipeline.Step` or `NewStep`.
- **Key[T]** — a typed identifier so steps agree on the shape of shared data. The underlying string type is `TaskKey`; raw keys work with the same options.
- **Result store** — downstream steps only start when every key in their `StepNeeds` list is present. You decide the dependency graph by choosing which keys to produce and consume; the plan checker enforces consistency.
- **StepContext** — the step's toolkit: typed reads/writes, colorized logging (`Info`, `Success`, `Warn`, `ErrorErr`, `InfoJSON`), and `Progress`. Regular stdout/stderr from your step is captured automatically and shown in the log pane.
- **Events** — every run publishes lifecycle events (`RunStarted`, `TaskStarted`, `TaskProgress`, `TaskLog`, `TaskFinished`, `RunFinished`, ...) to `Handle.Events()` and drives both the TUI and console renderers.

### Scheduling

Choose how steps are scheduled with `WithExecutionMode`:

- `clui.Sequential` (default): runs one step at a time in the order provided, blocking on dependencies.
- `clui.Parallel`: starts any step whose dependencies are already satisfied.
- Combine execution mode with step-level groups (`StepGroup`) to serialize deployments or fan out workers.

### Error handling and cancellation

If a step returns an error it is marked failed and reported through `Wait` as a `*StepError{ID, Title, Err}` (joined when several steps fail). Downstream steps that need its outputs stay pending unless you mark it `StepContinueOnError`. Use `StepRetries` to automatically re-run work. Cancel the entire run by canceling the root context, calling `handle.Cancel()`, or pressing `Ctrl+C` / `q` in the TUI.

---

## Interactive questions

Questions are steps too — they run inline in the pipeline and their answers become typed results for downstream steps:

```go
approvedKey := clui.NewKey[bool]("publish.approved")
pipeline.Ask(clui.Confirm("approve", "Approval", approvedKey, "Ship it?", true))
```

- `clui.Confirm(...)` records a boolean answer.
- `clui.Text(...)` records a string answer (placeholder, validation, suggestions, char limit).
- `clui.SelectQuestion(...)` records one choice from a list.
- `clui.HuhQuestion(...)` is the escape hatch: build a raw `huh.Form` plus a collector. The builder receives a snapshot of the results produced so far, so forms can branch on earlier answers.

When a question completes, its summary lines are appended to the log and the produced keys become available downstream.

---

## Options

- `WithExecutionMode(mode)` — sequential or parallel scheduling.
- `WithLogCapacity(lines)` — limit log lines retained per task (0 keeps everything).
- `WithTheme(theme)` — override the visual theme (see `Theme` and `DefaultTheme` to start).
- `WithStatusBar(func(RunSummary) string)` — render custom text at the footer.
- `WithTitle(title)` — heading shown above the panes.
- `WithAutoExit(on)` — auto-dismiss the UI when everything finishes (default `true`).
- `WithTUI(on)` — disable the Bubble Tea interface (falls back to console logs).
- `WithAltScreen(on)` — use the alternate screen buffer.
- `WithMaxHeight(n)` — clamp the UI height (handy inside CI logs).
- `WithConsoleWriter(writer)` — control the colorized writer steps log through.

### Keyboard shortcuts (TUI)

- `↑/k` and `↓/j`: move between steps.
- `f`: follow the most recently active step.
- `g` / `G`: jump to the top/bottom of the log.
- `Enter`: accept the prompt to exit when auto-exit is disabled.
- `q`, `Esc`, `Ctrl+C`: cancel the run.

---

## Integrating with Cobra commands

`clui.Bind` wires a command to a pipeline builder. The builder runs when the command executes (so flags and args shape the pipeline), the pipeline is validated and run, and any original `RunE` runs afterwards:

```go
func newDeployCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy the latest build",
	}

	clui.Bind(cmd, func(cmd *cobra.Command, args []string) (*clui.Pipeline, error) {
		p := clui.NewPipeline()
		p.Step("sync", syncConfig, clui.StepProvides(configKey))
		p.Ask(clui.Confirm("approve", "Approval", approvedKey, "Deploy?", true))
		return p, nil
	}, clui.WithTitle("Release Pipeline"))

	return cmd
}
```

See `go run ./examples/cobra` for the full pattern.

---

## Testing

- **Step functions in isolation**: `clui.NewTestStepContext(clui.TaskResult{key.TaskKey(): seed})` builds a `*StepContext` seeded with results — call your step function and assert on `sc.Result()` without running a pipeline.
- **Whole pipelines**: start them with `WithTUI(false)` and assert on `handle.Wait()`, `handle.Results()`, and `handle.State()`.
- **Injectable runner**: `clui.NewRunner(defaultOpts...)` returns a `Runner` value — pass it into dependency containers or test doubles; there is no global runner to reset.

---

## Console mode and headless environments

When `WithTUI(false)` is supplied, `clui` emits progress, logs, and results to stdout in a lightweight textual format (`-> step started`, `[id] log line`, ...). This works well for CI logs or when Bubble Tea is unavailable.

`WithAutoExit(false)` keeps the UI open after completion so users can review logs. Use `WithMaxHeight` to prevent overly tall renders when embedding the TUI inside another interface.

---

## Theming and status bar

`Theme` defines lipgloss styles for every surface (header title and hints, panes, log text, per-status badges, task list meta column). Start with `clui.DefaultTheme()` and mutate the styles you care about before passing it through `WithTheme`.

The TUI ships with sensible chrome out of the box: a header row with live status counters (`✓`/`✗`/`●`/`○`) and an elapsed timer, per-step spinners and progress, and a footer with an overall progress bar and key hints.

The status bar renderer receives a `RunSummary` (`Completed`, `Failed`, `Running`, `Total`, `Elapsed`). Return any string to replace the default footer.

---

## Examples

- `examples/pipeline`: the full showcase — steps, typed keys, progress, questions (`Confirm`, `Text`, custom `HuhQuestion`), custom theme and status bar.
- `examples/console`: streaming output with `WithTUI(false)`.
- `examples/cobra`: integrating pipelines into Cobra commands via `clui.Bind`.
- `examples/handle`: plan → start → events → typed results.

Run them with `go run ./examples/<name>`.

---

## Documentation

- Package reference: [pkg.go.dev](https://pkg.go.dev/github.com/clui/clui), generated from `doc.go` and doc comments.
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md): module map and data flow of the current code.
- [docs/DESIGN.md](docs/DESIGN.md): target design, decisions, and rationale.

---

## Contributing

- See `CONTRIBUTING.md` for setup, coding standards, and advice on shaping proposals.
- Issues and discussions are welcome—share ideas, bugs, or rough concepts and we can design the pipeline together.
- Start small: documentation fixes, example tweaks, or new themes are perfect first pull requests.
- When in doubt, open a draft PR early so we can review the UX together.

## Community & feedback

- Follow updates and changelog entries in the GitHub releases feed.
- File feature requests with context on the workflow you are automating—sample steps and desired output help a ton.
- If you're using `clui` in production, let us know! Success stories guide the roadmap and help prioritize future work.