# pipestep Architecture Guide

This document describes the structure, data flow, and integration points for the pipestep task runner library.

## High-Level Overview

- Go library for orchestrating step pipelines inside a Bubble Tea TUI or plain console, with progress, logging, and interactive prompts.
- Work units are `Step` values that share data through typed keys (`Key[T]`) and a central result store.
- A controller schedules steps (sequentially or in parallel), captures stdout/stderr output, and publishes lifecycle events to views for rendering.
- Options, theming, and console writers are pluggable so the host application can tune look and feel.
- Cobra binding and examples (`examples/...`) show how to embed the runner inside real CLI commands.

## Runtime Entrypoints

- `Pipeline.Start` / `pipestep.Start` (`pipeline.go`, `runtime.go`) is the entrypoint: it validates the graph via `Plan`, applies option overrides, wires the controller to a view (TUI or console), and returns a `Handle` immediately. `pipestep.Run` is `Start` + `Wait` sugar.
- `Pipeline.Plan` (`plan.go`) performs the graph checks — duplicate IDs, dangling `consumes` keys (with did-you-mean suggestions), keys produced by multiple steps, self-dependencies, and cycles — so wiring mistakes fail before any work starts instead of hanging at runtime. `Plan.Render` prints a human-readable preview (dry-run support).
- Questions join the same graph: `Pipeline.Ask` wraps a `QuestionSpec` as a step, so questions participate in dependency validation like any other work.
- `startRuntime` picks the view: `startTUIRuntime` (Bubble Tea program + event bridge) or `startConsoleRuntime` (event loop printing to stdout/stderr). Both return the same `Handle` type.

## Task & Data Model

- `Step` (`steps.go`) is the public work unit: ID, run function, typed needs/provides, and hints (title, group, retries, timeout, continue-on-error). Its fields are private — `NewStep` plus the `Step*` option helpers are the only construction path.
- `taskSpec` (`task.go`) is the internal, engine-facing form of a step (`stepsToSpecs` converts). It is not exported; the engine never sees `Step` directly.
- Typed keys (`task.go`) provide compile-time safety when shuttling values: `Key[T].Set`, `FromStep`, `MustFromStep`, `From`, `MustFrom`. Raw `TaskKey` values work with the same options for untyped data.
- Results are `TaskResult` maps keyed by `TaskKey`; steps record outputs through their `StepContext`, which materializes them when the step finishes.
- A thread-safe `resultStore` (`store.go`) tracks produced values and supports dependency checks.

## Questions & Interactive Prompts

- `QuestionSpec` (`questions.go`) mirrors steps but wraps interactive flows. Its run function receives a snapshot of results produced so far (`TaskResult`) and returns new outputs plus log summary lines.
- `Confirm`, `Text`, and `SelectQuestion` build the common prompt types on top of `HuhQuestion`; `HuhQuestion` is the escape hatch that hands back a raw `*huh.Form` plus a collector.
- Questions inherit the same dependency/production semantics as steps and are interleaved via `Pipeline.Ask`.

## Step Abstraction & Pipeline Builder

- `StepContext` offers ergonomic helpers for logging, progress, JSON output, and typed value access, and materializes outputs as a `TaskResult`. `NewTestStepContext` seeds one with results for unit-testing step functions in isolation.
- `Pipeline` (`pipeline.go`) is the builder: `Step` appends work, `Ask` appends questions, `Plan` validates, `Start` executes. `NewStep` builds reusable step definitions.

## Configuration, Theming, and Writers

- `Options` control execution mode, log retention, log view mode (per-step vs merged), theme, status bar, title, auto-exit, TUI toggle, alt screen, height, console writer, and the final report renderer (`options.go`).
- `DefaultTheme` (`theme.go`) defines lipgloss styles for list panes, viewport, divider, status bar, and per-status colors.
- `ConsoleWriter` abstraction (`writer.go`) prints colorized messages, renders JSON with syntax highlighting, and supports error/warning helpers. Inject a custom implementation with `WithConsoleWriter`.

## Controller Orchestration & Scheduling

- The controller (`controller.go`) orchestrates execution, keeping task state machines, dependency groups, event channels, and the shared result store. It is UI-agnostic: it publishes lifecycle `Event`s to an `eventBus` (`events.go`) instead of talking Bubble Tea directly.
- `Run` loops until all tasks finish or context cancels, reacting to controller events and rescheduling as dependencies resolve. Deferred cleanup order: unblock task goroutines (`stopped`), publish the aggregated result, then close the event bus.
- Task goroutines deliver internal events through `deliverEvent`, which drops events once the run loop has exited — cancelling a run never wedges a task goroutine on an unread channel.
- Sequential and parallel schedulers ensure prerequisites and group constraints are met before launching a task.
- `startTask` wraps each `taskSpec.run` with captured stdout/stderr (via `capture.go`) and progress reporting. When `taskSpec.timeout` (set via `StepTimeout`) is positive, each attempt gets a fresh `context.WithTimeout`; a deadline expiry fails the step rather than counting as a user cancellation.
- Failures trigger retries up to `maxAttempts`, logging retry diagnostics. Question steps pause the Bubble Tea program, run interactive prompts, summarize answers, then resume the UI.
- Task failures are recorded as `*StepError` (`errors.go`) carrying the step's ID and title; the run result is an `errors.Join` of those. `Summary` and `Results` expose mutex-guarded snapshots for external observers (`Handle.State`, `Handle.Results`).
- When a task fails terminally (retries exhausted), `cancelBlockedDependents` cancels the transitive closure of tasks that consume keys the failed task would have produced — each publishing a diagnostic and a canceled `TaskFinished` — so the run completes instead of hanging on keys nobody will produce. Independent branches are unaffected.
- When the UI exits first, the controller cancels outstanding tasks and surfaces aggregated errors.

## Events, Views, and Handles

- The engine publishes domain events (`events.go`): `RunStarted`, `TaskStarted`, `TaskProgress`, `TaskLog`, `TaskDiagnostic`, `TaskFinished`, `RunFinished`.
- `eventBus` fans events out to buffered subscriber channels without ever blocking the run; slow subscribers have events dropped rather than stalling execution. Subscribers: the TUI bridge, the console loop, and each `Handle.Events()` tap.
- TUI mode bridges events to the model via `forwardEvents`/`eventToTeaMsg` (`runtime.go`), which translate engine events into the `tea.Msg` values the model already handles — the model never sees engine internals. Inline question sessions remain the one tea-native message path (`teaUpdates` on the controller).
- Console mode (`console_runner.go`) subscribes to the same bus and prints a compact line per lifecycle event.
- `Handle` (`handle.go`) is the public control surface: `Wait`, `Done`, `Cancel`, `Results`, `State`, `Events`. One implementation (`runHandle`) serves both modes.

## UI Model & Rendering

- The Bubble Tea `model` (`model.go`) mirrors controller state. It consumes the `tea.Msg` stream produced by the event bridge (`forwardEvents`) and updates task logs, progress bars, and statuses. A one-second `tickMsg` loop keeps spinners (derived from wall-clock time) and the elapsed timer fresh between controller events.
- Keyboard handlers allow quitting, navigation, log scrolling (`g`/`G`), follow-mode toggling, and a log-view toggle (`l`: per-step vs merged, the latter interleaving every task's output with `[stepid]` prefixes). While the final report is on screen, the same keys scroll and jump within the report instead, page keys (`space`/`PgDn`/`PgUp`) page through it, and `b` goes back to the task view — `r` reopens the report at its previous scroll position (the rendered content is immutable once the run is over).
- `View` composes: a header row (title plus status counters and elapsed time), a split-pane body (task list with per-task percentage/duration meta, log viewport, progress panel), a status bar (custom renderer or a built-in overall-progress footer with key hints), and an exit prompt. In report mode the status bar is replaced by a slim footer with navigation hints only.
- The final report (`WithReport`): when the run finishes normally and the renderer returns non-empty output, it takes over the frame — full width, borderless, no pane chrome, only as tall as the rendered text needs (longer reports are capped at the body area and scroll) — and holds the UI open for the exit key (auto-exit is overridden). The renderer receives a `TaskResult` snapshot and shapes its own layout; a panicking renderer degrades to the normal completion flow.
- Log content is styled with `Theme.Log` and only re-set when it changes, so manual scrolling is not disrupted by periodic ticks.
- Layout routines adjust widths, heights, and progress bar width dynamically, respecting `MaxHeight` and theme styles.
- Summary data feeds the status bar renderers (`updateSummary`).

## Console Mode

- Even without TUI, the same controller and event bus drive execution. `startConsoleRuntime` subscribes a console loop to the bus and prints concise markers for task lifecycle events, including progress percentages and failure reasons.
- It guarantees the controller shuts down cleanly and propagates aggregated errors (`*StepError` joined).

## Auxiliary Infrastructure

- `captureTaskOutput` temporarily redirects `os.Stdout` and `os.Stderr` into pipes, streaming lines back into controller events while guarding against concurrent redirection.
- Messaging types (started, output, progress, finished, diagnostics, executor status) are defined in `messages.go` and drive TUI rendering.
- `taskStatus` in `status.go` standardizes state transitions.
- `Runner` (`runner.go`) executes pipelines; `NewRunner(defaults...)` returns a value you own — injectable, no global state.
- `Bind` (`cobra.go`) decorates a Cobra command with a pipeline builder: build on invocation, validate, run, then hand control back to the original `RunE`.

## Examples

- `examples/pipeline` demonstrates a themed end-to-end pipeline with `huh` questions, custom theme, status bar, and typed keys.
- `examples/console` shows a console-only flow with logging and JSON output.
- `examples/cobra` illustrates Cobra command wiring via `pipestep.Bind` that mixes steps and interactive approval paths.
- `examples/handle` demonstrates plan → start → events → typed results.