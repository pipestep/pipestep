# pipestep

[![Go Reference](https://pkg.go.dev/badge/github.com/pipestep/pipestep.svg)](https://pkg.go.dev/github.com/pipestep/pipestep)
[![Go Report Card](https://goreportcard.com/badge/github.com/pipestep/pipestep)](https://goreportcard.com/report/github.com/pipestep/pipestep)
[![CI](https://github.com/pipestep/pipestep/actions/workflows/ci.yml/badge.svg)](https://github.com/pipestep/pipestep/actions/workflows/ci.yml)

**A small pipeline runner for polished terminal workflows.** Describe your steps, wire them with typed keys, and `pipestep` renders live progress (Bubble Tea TUI, with a clean console fallback), interleaves interactive questions, and fails fast on wiring mistakes.

## Why pipestep

- One obvious path: build a `Pipeline`, validate it with `Plan`, run it with `Start`.
- Dependency wiring is checked before anything runs — typos, cycles, and duplicate producers produce readable errors, not hangs.
- Results escape the run: read typed values afterwards through `Key.From(handle.Results())`.
- Works anywhere Go runs: delightful TUI locally, minimal console output in CI or headless environments.
- Embeds cleanly: Cobra binding, theming, injectable runner, no global state.

Try the experience straight from the module:

```bash
go run github.com/pipestep/pipestep/examples/pipeline
```

Prefer streaming logs only?

```bash
go run github.com/pipestep/pipestep/examples/console
```

---

## Installation

```bash
go get github.com/pipestep/pipestep@latest   # latest stable release
go get github.com/pipestep/pipestep@dev      # latest pre-release (dev branch head)
```

---

## Quick start

```go
package main

import (
	"context"
	"fmt"

	pipestep "github.com/pipestep/pipestep"
)

var processedKey = pipestep.NewKey[string]("data.processed")

func main() {
	err := pipestep.Run(context.Background(), func(p *pipestep.Pipeline) {
		p.Step("process", func(ctx context.Context, step *pipestep.StepContext) error {
			step.Progress(0.25, "warming up")
			fmt.Println("doing work...")           // captured and shown per task
			processedKey.Set(step, "result")       // typed output
			return nil
		}, pipestep.StepTitle("Process input"), pipestep.StepProvides(processedKey))

		p.Step("report", func(ctx context.Context, step *pipestep.StepContext) error {
			fmt.Println("received:", processedKey.MustFromStep(step))
			return nil
		}, pipestep.StepTitle("Report results"), pipestep.StepNeeds(processedKey))
	}, pipestep.WithTitle("My Pipeline"))

	if err != nil {
		panic(err)
	}
}
```

`pipestep.Run` blocks until the pipeline finishes. Add `pipestep.WithTUI(false)` for console-only output. The full control surface is `Start`, below.

### Plans, handles, and results

`Start` **validates the graph before anything runs** (typos in keys, cycles, duplicate IDs fail fast with a readable error) and returns a `Handle` you can use to observe, cancel, and read the results of the run:

```go
pipeline := pipestep.NewPipeline()
pipeline.Step("fetch", fetch, pipestep.StepProvides(rawKey))
pipeline.Step("process", process, pipestep.StepNeeds(rawKey), pipestep.StepProvides(processedKey))

// Optional: inspect (or print for --dry-run style output) before executing.
plan, err := pipeline.Plan()
fmt.Print(plan.Render())

handle, err := pipeline.Start(ctx, pipestep.WithTitle("My Pipeline"))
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
var stepErr *pipestep.StepError
if errors.As(err, &stepErr) {
	log.Printf("step %q failed: %v", stepErr.ID, stepErr.Err)
}

// Results escape the run: read typed values afterwards.
processed, ok := processedKey.From(handle.Results())
```

Other handle capabilities: `handle.Cancel()` to stop the run, `handle.State()` for a live `RunSummary`, and per-step timeouts via `pipestep.StepTimeout(d)`.

See `go run ./examples/handle` for a complete runnable version.

### Step essentials

- Declare strongly typed keys at package level with `pipestep.NewKey[T]("store.token")`.
- Wire dependencies with `pipestep.StepNeeds(...)` / `pipestep.StepProvides(...)` — every consumed key must be produced by exactly one step, enforced at plan time.
- Publish outputs with `key.Set(step, value)`; read them with `key.FromStep(step)` / `key.MustFromStep(step)`.
- Report progress with `step.Progress(percent, note)` while regular `fmt.Print*` output is captured automatically per task — even in parallel mode.
- Tune execution with `pipestep.StepGroup("deploy")`, `pipestep.StepRetries(3)`, `pipestep.StepContinueOnError()`, and `pipestep.StepTimeout(d)` to serialize critical sections, retry flaky work, survive non-fatal failures, or bound slow steps.
- Reuse steps with `pipestep.NewStep(id, run, opts...)`.

### Pipeline helpers

- `pipestep.Start(ctx, build, opts...)` / `(*pipestep.Pipeline).Start(ctx, opts...)` — validate the graph, then execute immediately, returning a `Handle` (wait, cancel, results, events). The recommended entry point.
- `pipestep.Run(ctx, build, opts...)` — blocking sugar: `Start` + `Wait`.
- `(*pipestep.Pipeline).Plan()` — validate the graph and get a `*Plan`; `plan.Render()` prints a human-readable preview (handy for `--dry-run`).
- `pipestep.NewPipeline()` — assemble a pipeline ahead of time and call `Start` later.
- `(*pipestep.Pipeline).Step(id, run, opts...)` — append a step using the option helpers (`pipestep.StepTitle`, `pipestep.StepNeeds`, `pipestep.StepProvides`, `pipestep.StepTimeout`, ...).
- `(*pipestep.Pipeline).Ask(spec)` — interleave an interactive prompt alongside automated work; `pipestep.Confirm`, `pipestep.Text`, and `pipestep.SelectQuestion` build the common ones with typed keys.
- `pipestep.NewStep(id, run, opts...)` — construct reusable step definitions.
- `pipestep.NewRunner(defaultOpts...)` — an injectable `Runner` value with your preferred defaults (no global state).

---

## Core concepts

- **Step** — one unit of work: an ID, a `StepFunc` (`func(ctx, *StepContext) error`), and typed needs/provides keys. Build them with `Pipeline.Step` or `NewStep`.
- **Key[T]** — a typed identifier so steps agree on the shape of shared data. The underlying string type is `TaskKey`; raw keys work with the same options.
- **Result store** — downstream steps only start when every key in their `StepNeeds` list is present. You decide the dependency graph by choosing which keys to produce and consume; the plan checker enforces consistency.
- **StepContext** — the step's toolkit: typed reads/writes, colorized logging (`Info`, `Success`, `Warn`, `ErrorErr`, `InfoJSON`), and `Progress`. Regular stdout/stderr from your step is captured automatically and shown in the log pane.
- **Events** — every run publishes lifecycle events (`RunStarted`, `TaskStarted`, `TaskProgress`, `TaskLog`, `TaskFinished`, `RunFinished`, ...) to `Handle.Events()` and drives both the TUI and console renderers.

### Scheduling

Choose how steps are scheduled with `WithExecutionMode`:

- `pipestep.Sequential` (default): runs one step at a time in the order provided, blocking on dependencies.
- `pipestep.Parallel`: starts any step whose dependencies are already satisfied.
- Combine execution mode with step-level groups (`StepGroup`) to serialize deployments or fan out workers.

### Error handling and cancellation

If a step returns an error it is marked failed and reported through `Wait` as a `*StepError{ID, Title, Err}` (joined when several steps fail). Downstream steps that need its outputs stay pending unless you mark it `StepContinueOnError`. Use `StepRetries` to automatically re-run work. Cancel the entire run by canceling the root context, calling `handle.Cancel()`, or pressing `Ctrl+C` / `q` in the TUI.

---

## Interactive questions

Questions are steps too — they run inline in the pipeline and their answers become typed results for downstream steps:

```go
approvedKey := pipestep.NewKey[bool]("publish.approved")
pipeline.Ask(pipestep.Confirm("approve", "Approval", approvedKey, "Ship it?", true))
```

- `pipestep.Confirm(...)` records a boolean answer.
- `pipestep.Text(...)` records a string answer (placeholder, validation, suggestions, char limit).
- `pipestep.SelectQuestion(...)` records one choice from a list.
- `pipestep.HuhQuestion(...)` is the escape hatch: build a raw `huh.Form` plus a collector. The builder receives a snapshot of the results produced so far, so forms can branch on earlier answers.

When a question completes, its summary lines are appended to the log and the produced keys become available downstream.

---

## Options

- `WithExecutionMode(mode)` — sequential or parallel scheduling.
- `WithLogCapacity(lines)` — limit log lines retained per task (0 keeps everything).
- `WithLogView(view)` — default log pane mode: `PerStepLogs` (default) or `MergedLogs`; the `l` key toggles at runtime.
- `WithTheme(theme)` — override the visual theme (see `Theme` and `DefaultTheme` to start).
- `WithStatusBar(func(RunSummary) string)` — render custom text at the footer.
- `WithTitle(title)` — heading shown above the panes.
- `WithAutoExit(on)` — auto-dismiss the UI when everything finishes (default `true`).
- `WithTUI(on)` — disable the Bubble Tea interface (falls back to console logs).
- `WithAltScreen(on)` — use the alternate screen buffer.
- `WithMaxHeight(n)` — clamp the UI height (handy inside CI logs).
- `WithConsoleWriter(writer)` — control the colorized writer steps log through.
- `WithReport(render)` — show a final report panel when the run finishes (TUI only; see below).

### Keyboard shortcuts (TUI)

- `↑/k` and `↓/j`: move between steps.
- `f`: follow the most recently active step.
- `g` / `G`: jump to the top/bottom of the log.
- `l`: toggle the log pane between per-step (selected step only) and merged (whole run, lines prefixed with their step id) mode.
- `Enter`: accept the prompt to exit when auto-exit is disabled.
- `q`, `Esc`, `Ctrl+C`: cancel the run.

When the final report is on screen (see below):

- `↑/k` and `↓/j` scroll the report line by line; `space`, `PgDn`, `PgUp` page through it.
- `g` / `G` jump to its top/bottom.
- `b` (or `h` / `←`): go back to the task view, keeping the run's final state. `r` brings the report back — the scroll position is preserved.

### Final report

For "pipeline as data gathering, report as the product" workflows, register a renderer with `WithReport`. When the run finishes normally, it is called with a snapshot of the produced results, and its output takes over the TUI frame — full width, borderless, no chrome — only as tall as the rendered text needs (longer reports scroll within the frame). Shape its layout (sections, separators, colors) in the renderer; pipestep prints what you return. Auto-exit is overridden while a report is shown, so the UI waits for `Enter` (or `Ctrl+C`) before the program exits and `Wait` returns:

```go
err := pipestep.Run(ctx, configurePipeline,
	pipestep.WithReport(func(results pipestep.TaskResult) string {
		target := targetKey.From(results) // typed access, like everywhere else
		return lipgloss.JoinVertical(lipgloss.Left,
			"Publish Report",
			"=============",
			fmt.Sprintf("Target: %s", target),
		)
	}),
)
```

The renderer returns any string block — plain text or lipgloss-styled (plain lines pick up the theme's log color; lines that already carry ANSI styling pass through untouched). Return an empty string to keep the normal completion flow, e.g. when a condition makes the report irrelevant. The report is ignored in console mode (`WithTUI(false)`).

While the report is on screen the footer drops the task view's progress bar in favor of navigation hints. Page through long reports with `space` / `PgDn` / `PgUp`, and press `b` to go back to the task view — the run's final state (task list, per-step or merged logs) is preserved. `r` brings the report back at the same scroll position, and the exit keys still exit.

---

## Integrating with Cobra commands

`pipestep.Bind` wires a command to a pipeline builder. The builder runs when the command executes (so flags and args shape the pipeline), the pipeline is validated and run, and any original `RunE` runs afterwards:

```go
func newDeployCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy the latest build",
	}

	pipestep.Bind(cmd, func(cmd *cobra.Command, args []string) (*pipestep.Pipeline, error) {
		p := pipestep.NewPipeline()
		p.Step("sync", syncConfig, pipestep.StepProvides(configKey))
		p.Ask(pipestep.Confirm("approve", "Approval", approvedKey, "Deploy?", true))
		return p, nil
	}, pipestep.WithTitle("Release Pipeline"))

	return cmd
}
```

See `go run ./examples/cobra` for the full pattern.

---

## Testing

- **Step functions in isolation**: `pipestep.NewTestStepContext(pipestep.TaskResult{key.TaskKey(): seed})` builds a `*StepContext` seeded with results — call your step function and assert on `sc.Result()` without running a pipeline.
- **Whole pipelines**: start them with `WithTUI(false)` and assert on `handle.Wait()`, `handle.Results()`, and `handle.State()`.
- **Injectable runner**: `pipestep.NewRunner(defaultOpts...)` returns a `Runner` value — pass it into dependency containers or test doubles; there is no global runner to reset.

---

## Console mode and headless environments

When `WithTUI(false)` is supplied, `pipestep` emits progress, logs, and results to stdout in a lightweight textual format (`-> step started`, `[id] log line`, ...). This works well for CI logs or when Bubble Tea is unavailable.

`WithAutoExit(false)` keeps the UI open after completion so users can review logs. Use `WithMaxHeight` to prevent overly tall renders when embedding the TUI inside another interface.

---

## Theming and status bar

`Theme` defines lipgloss styles for every surface (header title and hints, panes, log text, per-status badges, task list meta column). Start with `pipestep.DefaultTheme()` and mutate the styles you care about before passing it through `WithTheme`.

The TUI ships with sensible chrome out of the box: a header row with live status counters (`✓`/`✗`/`●`/`○`) and an elapsed timer, per-step spinners and progress, and a footer with an overall progress bar and key hints.

The status bar renderer receives a `RunSummary` (`Completed`, `Failed`, `Running`, `Total`, `Elapsed`). Return any string to replace the default footer.

---

## Examples

- `examples/pipeline`: the full showcase — steps, typed keys, progress, questions (`Confirm`, `Text`, custom `HuhQuestion`), custom theme and status bar.
- `examples/console`: streaming output with `WithTUI(false)`.
- `examples/cobra`: integrating pipelines into Cobra commands via `pipestep.Bind`.
- `examples/handle`: plan → start → events → typed results.

Run them with `go run ./examples/<name>`.

---

## Documentation

- Package reference: [pkg.go.dev](https://pkg.go.dev/github.com/pipestep/pipestep), generated from `doc.go` and doc comments.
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
- If you're using `pipestep` in production, let us know! Success stories guide the roadmap and help prioritize future work.