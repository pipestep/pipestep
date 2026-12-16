# clui

[![Go Reference](https://pkg.go.dev/badge/github.com/clui/clui.svg)](https://pkg.go.dev/github.com/clui/clui)
[![Go Report Card](https://goreportcard.com/badge/github.com/clui/clui)](https://goreportcard.com/report/github.com/clui/clui)

**Craft polished, dependency-aware terminal workflows without rewriting your automation.** `clui` wraps the steps you already own in a Bubble Tea interface (with a clean console fallback) so teammates can follow progress, answer questions, and debug issues together.

## Why teams pick clui

- Opinionated pipeline runner with live progress panes, structured logs, prompts, and dependency wiring.
- Works anywhere Go runs: delightful TUI locally, minimal console output in CI or headless environments.
- Easy to embed and extend: helpers for Cobra CLIs, theming, custom prompters, and fake runners for tests.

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

Install the module and browse the runnable demo:

```bash
go get github.com/clui/clui
go run github.com/clui/clui/examples/pipeline
```

To embed `clui` in your program, call `clui.Run` and describe the pipeline inline using the fluent helpers:

```go
package main

import (
 "context"
 "fmt"

 clui "github.com/clui/clui"
)

const processedKey = "data.processed"

func main() {
 err := clui.Run(context.Background(), func(p *clui.Pipeline) {
  p.Step("process", func(ctx context.Context, step *clui.StepContext) error {
   step.Progress(0.25, "warming up")
   fmt.Println("doing work...")
   step.Set(processedKey, "result")
   return nil
  },
   clui.StepTitle("Process input"),
   clui.StepProvides(processedKey),
  )

  p.Step("report", func(ctx context.Context, step *clui.StepContext) error {
   fmt.Println("received:", clui.StepMustAs[string](step, processedKey))
   return nil
  },
   clui.StepTitle("Report results"),
   clui.StepNeeds(processedKey),
  )
 }, clui.WithTitle("My Pipeline"))

 if err != nil {
  panic(err)
 }
}
```

Run the program to see the UI. The same builder works for console-only runs—add `clui.WithTUI(false)` to fall back to streaming stdout.

### Plans, handles, and results

The most ergonomic way to run a pipeline is `Start`: it **validates the graph before anything runs** (typos in keys, cycles, duplicate IDs fail fast with a readable error instead of hanging), and it returns a `Handle` you can use to observe, cancel, and — importantly — **read the results** of the run:

```go
pipeline := clui.NewPipeline()
pipeline.Step("fetch", fetch, clui.StepProvidesKeys(rawKey))
pipeline.Step("process", process, clui.StepNeedsKeys(rawKey), clui.StepProvidesKeys(processedKey))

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

Other handle capabilities: `handle.Cancel()` to stop the run, `handle.State()` for a live `RunSummary`, and per-step timeouts via `clui.StepTimeout(d)`. Questions get short typed aliases too: `pipeline.Ask(clui.Confirm("approve", "Approval", approvedKey, "Ship it?", true))` (also `clui.Text`, `clui.SelectQuestion`).

Prefer injectable runners? `clui.NewRunner(defaultOpts...)` returns a `Runner` value you own — no global state, safe for dependency containers and parallel tests. The blocking `clui.Run` helper remains as `Start` + `Wait` sugar.

See `go run ./examples/handle` for a complete runnable version.

### Step essentials

- Declare strongly typed keys with `clui.NewKey[T]("store.token")` and wire dependencies via `clui.StepNeedsKeys(...)` / `clui.StepProvidesKeys(...)`.
- Publish outputs with `key.Set(step, value)` (or fall back to `step.Set`) and read them later through `key.MustFromStep(step)` / `clui.StepMustGetKey`.
- Report progress with `step.Progress(percent, note)` while regular `fmt.Print*` output is automatically captured per task—even with parallel execution.
- Tune execution with `clui.StepGroup("deploy")`, `clui.StepRetries(3)`, and `clui.StepContinueOnError()` to serialize critical sections, retry flaky work, or keep the pipeline moving after non-fatal failures.
- Prefer the builder helpers such as `clui.NewStep` plus `clui.StepTitle`, `clui.StepDescription`, and the options above to keep declarations concise.

Prefer the pipeline helpers (`clui.Run`, `clui.Pipeline.Step`, `clui.Sequence`) for everyday pipelines. Drop down to the Task API described below when you need parallel scheduling, fine-grained validation, or custom question wiring.

### Pipeline helpers

- `clui.Start(ctx, build, opts...)` / `(*clui.Pipeline).Start(ctx, opts...)` — validate the graph, then execute immediately, returning a `Handle` (wait, cancel, results, events). The recommended entry point.
- `clui.Run(ctx, build, opts...)` — blocking sugar: `Start` + `Wait`.
- `(*clui.Pipeline).Plan()` — validate the graph and get a `*Plan`; `plan.Render()` prints a human-readable preview (handy for `--dry-run`).
- `clui.NewPipeline(steps...)` / `clui.Sequence(steps...)` — assemble a pipeline ahead of time and call `Start`/`Run` later.
- `(*clui.Pipeline).Step(id, run, opts...)` — append a step using the option helpers (`clui.StepTitle`, `clui.StepNeeds`, `clui.StepProvides`, `clui.StepTimeout`, etc.).
- `(*clui.Pipeline).Ask(spec)` / `(*clui.Pipeline).Question(spec)` — interleave interactive prompts alongside automated work; `clui.Confirm`, `clui.Text`, and `clui.SelectQuestion` build the common ones with typed keys.
- `clui.NewStep(id, run, opts...)` — construct reusable step definitions.
- `clui.NewRunner(defaultOpts...)` — an injectable `Runner` value with your preferred defaults (no global state).

The sections below document every exported piece you can use to build richer experiences.

---

## Core concepts

- **TaskSpec** describes one unit of work. Provide:
  - `ID` (unique within the run) and optional `Title` / `Description`.
  - `Consumes`: a slice of `TaskKey` identifiers that must be available before the task can start.
  - `Produces`: advisory list of keys the task may return.
  - `Run`: your `TaskRunner` function.
- **Key[T]** declares typed identifiers so steps agree on the shape of shared data.
- **TaskRunner** has the signature `func(context.Context, TaskInputs, TaskReporter) (TaskResult, error)`.
  - Read upstream results via the `TaskInputs` helper (`Get`, `MustGet`, `As[T]`, `MustAs[T]`).
  - Emit outputs via `clui.ResultBuilder` / `clui.BuildResult` or by returning the map produced by your `StepContext`.
  - Return `clui.NoResult()` when a task does not produce values.
- Access the colorized writer with `clui.WriterFromContext(ctx)` to emit consistent logs from lower-level `TaskRunner`s.
- **TaskKey** is the underlying string identifier used by `Key[T]`.
- **TaskReporter** lets you stream structured progress (`reporter.Progress(percent, note)`) back to the UI. Standard output / error from your task is captured automatically and displayed in the log pane.
- **Result store**: downstream tasks only start when every key listed in their `Consumes` slice is present. You decide the dependency graph by choosing which keys to produce and consume.

### Scheduling

Choose how tasks are scheduled with `WithExecutionMode`:

- `clui.Sequential` (default): runs one task at a time in the order provided, blocking on dependencies.
- `clui.Parallel`: starts any task whose dependencies are already satisfied. Tasks can still block if their dependencies are not ready yet.
- Combine execution mode with step-level groups and retries to serialize deployments, fan out workers, or automatically re-run flaky steps without leaving the UI.

### Error handling and cancellation

If a task returns an error, it is marked as failed and the run summary reflects the failure. Downstream tasks that require its outputs will stay pending unless you handle the error and still return the needed keys. Use `clui.StepRetries` to automatically re-run work, or `clui.StepContinueOnError` when a failure should not block the rest of the pipeline. Cancel the entire run by canceling the root context (`context.WithCancel`) or pressing `Ctrl+C` / `q` in the TUI.

---

## Interactive questions

Interactive prompts are represented by `QuestionSpec`. Questions can be interleaved with tasks by wrapping them with `clui.QuestionTask`.

There are two common ways to build a question:

1. **Use the helpers backed by Charm's `huh` components**:
   - `clui.ConfirmQuestion(...)` records a boolean answer.
   - `clui.TextQuestion(...)` records a string answer (supports placeholder, validation, suggestions, char limit).
2. **Build your own with `clui.HuhQuestion`**:
   - Provide a builder that returns a configured `*huh.Form` and a collector function to translate responses into a `TaskResult`.

Every question receives the same `TaskInputs` view as tasks, so you can branch the form based on prior answers, e.g. change choices depending on earlier selections.

When a question completes, the summary lines you return are appended to the log pane and the produced keys become available to downstream tasks.

---

## Running the UI

`clui.Run(ctx, buildPipeline, opts...)` is the easiest entry point for the high-level API. Supply a function that receives a `*clui.Pipeline`, call `Step`/`Question`, and the helper validates the pipeline before execution.

Already have a slice of steps? `RunSteps(ctx, steps, opts...)` converts them to task specs and hands them off to the runner.

`RunTasksUI(ctx, specs, opts...)` remains available when you build `TaskSpec` values yourself. A nil or zero-length `specs` slice returns an error. The function:

1. Applies the provided `Option` values onto a copy of the default `Options`.
2. Validates task IDs, question specs, and run functions.
3. Launches the Bubble Tea program if `UseTUI` is true, otherwise falls back to a streamed console renderer.

To interleave existing questions with tasks, wrap each `QuestionSpec` using `clui.QuestionTask(question)` and append it to the `TaskSpec` slice before handing it to `RunTasksUI`.

### Options

- `WithExecutionMode(mode)` — sequential or parallel scheduling.
- `WithLogCapacity(lines)` — limit log lines retained per task (0 keeps everything).
- `WithTheme(theme)` — override the visual theme (see `Theme` and `DefaultTheme` to start).
- `WithStatusBar(func(RunSummary) string)` — render custom text at the footer.
- `WithTitle(title)` — heading shown above the panes.
- `WithAutoExit(on)` — auto-dismiss the UI when everything finishes (default `true`).
- `WithTUI(on)` — disable the Bubble Tea interface (falls back to console logs).
- `WithMaxHeight(n)` — clamp the UI height (handy inside CI logs).
- `WithPrompter(prompter)` — inject your own `Prompter` implementation for selecting options or running questions.

### Keyboard shortcuts (TUI)

- `↑/k` and `↓/j`: move between tasks.
- `f`: follow the most recently active task.
- `Enter`: accept the prompt to exit when auto-exit is disabled.
- `q`, `Esc`, `Ctrl+C`: cancel the run.

---

## Prompt backends and contexts

Tasks can ask users to choose from lists without building a full `huh` form via `clui.PromptSelect(ctx, prompt, []PromptOption)`.

- A `Prompter` implements `Select(ctx, prompt, options)`.
- `clui.NewStdPrompter` provides a simple stdin/stdout backed implementation.
- Set the default globally with `clui.SetDefaultPrompter`.
- Override the prompt backend for a single run by passing `WithPrompter`.
- Propagate a custom prompter through nested contexts using `clui.ContextWithPrompter` and retrieve it with `clui.PrompterFromContext`.

When you build your own prompt backend (for example to embed in a GUI application), implement the `Prompter` interface and wire it in via these hooks.

---

## Integrating with Cobra commands

`clui` ships with helpers for the popular `spf13/cobra` CLI framework.

```go
import (
 "context"
 "github.com/spf13/cobra"
 clui "github.com/clui/clui"
)

func newDeployCmd() *cobra.Command {
 cmd := &cobra.Command{
  Use:   "deploy",
  Short: "Deploy the latest build",
 }

 clui.AttachSteps(cmd, func(cmd *cobra.Command, args []string) ([]clui.Step, error) {
  return []clui.Step{
   {
    ID:    "sync",
    Title: "Sync configuration",
    Run: func(ctx context.Context, step *clui.StepContext) error {
     // gather flags, call services, write outputs with step.Set(...)
     return nil
    },
   },
  }, nil
 }, clui.WithTitle("Release Pipeline"))

 return cmd
}
```

- `AttachSteps` is the simplest integration path: return a slice of steps based on flags/args and let `clui` handle the rest.
- Need lower-level control or to interleave question specs manually? `AttachToCommand` and `AttachPipelineToCommand` remain available and accept the legacy provider signatures.
- All helpers call the current `Runner`, so you can swap in a fake during tests without touching command wiring.
- If a provider returns no work, the helpers abort with an error to avoid silent success.

---

## Testing and custom runners

Everything routes through the `Runner` interface:

```go
type Runner interface {
 Run(ctx context.Context, specs []TaskSpec, opts ...Option) error
}
```

- The default runner is `RunTasksUI`. Swap it by calling `clui.SetRunner(customRunner)` and keep the restore function to revert after tests.
- Providing a fake runner lets you test Cobra commands without spinning up the UI. For example, capture the incoming specs and assert the dependency wiring.
- When testing individual tasks, use `clui.NewTaskInputs` with seed data to invoke your `TaskRunner` directly.

---

## Console mode and headless environments

When `WithTUI(false)` is supplied, `clui` emits progress, logs, and results to stdout in a lightweight textual format (`-> task started`, `[id] log line`, etc.). This works well for CI logs or when Bubble Tea is unavailable.

`WithAutoExit(false)` keeps the UI open after completion so users can review logs. The footer will prompt them to press `Enter` or `Ctrl+C` to exit.

Use `WithMaxHeight` to prevent overly tall renders when embedding the TUI inside another interface.

---

## Theming and status bar

`Theme` defines lipgloss styles for every surface (header title and hints, panes, log text, per-status badges, task list meta column). Start with `clui.DefaultTheme()` and mutate the styles you care about before passing it through `WithTheme`.

The TUI ships with sensible chrome out of the box:

- A header row with the title on the left and live status counters (`✔`/`✖`/`◐`/`○`) plus an elapsed timer on the right.
- A footer with an overall progress bar and key hints; running tasks animate with a spinner and show their percentage, finished tasks show their duration.
- Keys: `↑/↓` (or `j/k`) select a task, `g`/`G` jump to the top/bottom of the log, `f` re-enables follow mode, `q`/`Esc`/`Ctrl+C` cancels and quits.

The status bar renderer receives a `RunSummary` (`Completed`, `Failed`, `Running`, `Total`, `Elapsed`). Return any string to replace the default footer. Combine this with custom themes to match your brand.

---

## Example project

Browse `example/main.go` for a full pipeline that demonstrates:

- Declaring cross-task dependencies (`TaskKey` constants).
- Simulating work while streaming logs and progress updates.
- Mixing questions (`ConfirmQuestion`, custom `HuhQuestion`) with automated tasks.
- Switching to the built-in CLI prompt backend via `WithPrompter`.

Run it with `go run ./examples/pipeline`.

Additional examples:

- `examples/console`: demonstrates streaming output with `WithTUI(false)`.
- `examples/cobra`: shows how to integrate pipelines into Cobra commands via `clui.AttachSteps`.

---

## Integration checklist

1. **Model your workflow** - identify the discrete steps and the data they share.
2. **Name shared values** - pick string keys (e.g. `build.artifact`) for anything steps pass downstream.
3. **Implement steps** - use `clui.Run` (or `clui.NewPipeline`) to add steps with `Pipeline.Step`, calling `step.Set` to publish outputs and `clui.StepMustAs`/`step.Get` to read earlier values.
4. **Hook it up** - execute the pipeline with `clui.Run` or expose it through Cobra using `clui.AttachSteps`.
5. **Add questions (optional)** - wrap existing `QuestionSpec` values with `clui.StepQuestion` when you need interactive input.
6. **Tune the fit** - set options for scheduling, theming, status bar, prompt behavior, or swap to console mode.
7. **Test** - swap the runner with `clui.SetRunner` in tests and assert the steps/specs your commands produce. Drop to `TaskSpec` only when you need that extra control.

With these pieces in place, `clui` gives your automation pipelines a friendly, discoverable interface without rewriting existing logic.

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
