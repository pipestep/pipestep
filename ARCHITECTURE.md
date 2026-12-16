# CLUI Architecture Guide

This document describes the structure, data flow, and integration points for the CLUI task runner library.

## High-Level Overview

- Go library for orchestrating task pipelines inside a Bubble Tea TUI or plain console, with progress, logging, and interactive prompts.
- Work units are expressed as `TaskSpec` structs or simplified `Step` builders that share data through typed keys and a central result store.
- A controller schedules tasks (sequentially or in parallel), captures stdout/stderr output, and streams updates to the UI model for rendering.
- Options, theming, console writers, and prompters are pluggable so the host application can tune look, feel, and interaction patterns.
- Cobra integration and examples (`examples/...`) show how to embed the runner inside real CLI commands.

## Runtime Entrypoints

- `Pipeline.Start` / `clui.Start` (`pipeline.go`, `runtime.go`) is the recommended entrypoint: it validates the graph via `Plan`, applies option overrides, wires the controller to a view (TUI or console), and returns a `Handle` immediately.
- `RunTasksUI` / `RunSteps` / `clui.Run` remain available for the legacy path: they run the older, lighter `validateSpecs` checks (IDs, duplicates, `Run` presence, retry limits) without graph validation.
- `Pipeline.Plan` (`plan.go`) performs the strict graph checks — duplicate IDs, dangling `Consumes` keys (with did-you-mean suggestions), keys produced by multiple steps, self-dependencies, and cycles — so wiring mistakes fail before any work starts instead of hanging at runtime. `Plan.Render` prints a human-readable preview (dry-run support).
- To mix questions with tasks manually, wrap each `QuestionSpec` with `QuestionTask` before appending it to the `TaskSpec` slice.
- `startRuntime` picks the view: `startTUIRuntime` (Bubble Tea program + event bridge) or `startConsoleRuntime` (event loop printing to stdout/stderr). Both return the same `Handle` type.

## Task & Data Model

- `TaskSpec` (`task.go`) is the core contract for work units. It declares dependency keys, produced keys, retry and grouping hints, and a `TaskRunner` that receives a read-only `TaskInputs` view plus a `TaskReporter`.
- Typed keys (`task.go`) provide compile-time safety when shuttling values: helpers such as `Key[T].Set`, `MustFromStep`, and `With` reduce casting boilerplate.
- Results are maps keyed by `TaskKey`, with builders (`task.go`) to assemble outputs fluently.
- A thread-safe `resultStore` (`store.go`) tracks produced values and supports dependency checks.

## Questions & Interactive Prompts

- `QuestionSpec` mirrors tasks but wraps interactive flows (`questions.go`). A `QuestionRunner` inspects prior results and returns new outputs and log summaries.
- `HuhQuestion` bridges to Charm’s `huh` forms, while helpers such as `ConfirmQuestion` and `TextQuestion` expose common prompt types with optional validators and typed key variants.
- Question specs inherit the same dependency/production semantics as tasks and are wrapped via `QuestionTask` when interleaved.

## Step Abstraction & Pipeline Builder

- `Step` (`steps.go`) wraps `TaskSpec` creation for simpler flows. `NewStep` plus option builders configure titles, dependencies, produced keys, grouping, retries, and error tolerance.
- `StepContext` offers ergonomic helpers for logging, progress, JSON output, and value access, and materializes outputs as a `TaskResult`.
- `RunSteps` converts steps to specs and delegates to the main runner.
- `Pipeline` (`pipeline.go`) is a fluent builder for sequencing steps and questions, with `Run` executing them directly.

## Configuration, Theming, and Writers

- `Options` control execution mode, log retention, theme, status bar, title, auto-exit, TUI toggle, height, prompter, and console writer (`options.go`).
- `DefaultTheme` (`theme.go`) defines lipgloss styles for list panes, viewport, divider, status bar, and per-status colors.
- `ConsoleWriter` abstraction (`writer.go`) prints colorized messages, renders JSON with syntax highlighting, and supports error/warning helpers.
- `ContextWithWriter` allows callers to inject custom writers for tests or customization.

## Controller Orchestration & Scheduling

- The controller (`controller.go`) orchestrates execution, keeping task state machines, dependency groups, event channels, and the shared result store. It is UI-agnostic: it publishes lifecycle `Event`s to an `eventBus` (`events.go`) instead of talking Bubble Tea directly.
- `Run` loops until all tasks finish or context cancels, reacting to controller events and rescheduling as dependencies resolve. Deferred cleanup order: unblock task goroutines (`stopped`), publish the aggregated result, then close the event bus.
- Task goroutines deliver internal events through `deliverEvent`, which drops events once the run loop has exited — cancelling a run never wedges a task goroutine on an unread channel.
- Sequential and parallel schedulers ensure prerequisites and group constraints are met before launching a task.
- `startTask` wraps each `TaskSpec.Run` with captured stdout/stderr (via `capture.go`) and progress reporting. When `TaskSpec.Timeout` (set via `StepTimeout`) is positive, each attempt gets a fresh `context.WithTimeout`; a deadline expiry fails the step rather than counting as a user cancellation.
- Failures trigger retries up to `MaxAttempts`, logging retry diagnostics. Question tasks pause the Bubble Tea program, run interactive prompts, summarize answers, then resume the UI.
- Task failures are recorded as `*StepError` (`errors.go`) carrying the step's ID and title; the run result is an `errors.Join` of those. `Summary` and `Results` expose mutex-guarded snapshots for external observers (`Handle.State`, `Handle.Results`).
- When the UI exits first, the controller cancels outstanding tasks and surfaces aggregated errors.

## Events, Views, and Handles

- The engine publishes domain events (`events.go`): `RunStarted`, `TaskStarted`, `TaskProgress`, `TaskLog`, `TaskDiagnostic`, `TaskFinished`, `RunFinished`.
- `eventBus` fans events out to buffered subscriber channels without ever blocking the run; slow subscribers have events dropped rather than stalling execution. Subscribers: the TUI bridge, the console loop, and each `Handle.Events()` tap.
- TUI mode bridges events to the model via `forwardEvents`/`eventToTeaMsg` (`runtime.go`), which translate engine events into the `tea.Msg` values the model already handles — the model never sees engine internals. Inline question sessions remain the one tea-native message path (`teaUpdates` on the controller).
- Console mode (`console_runner.go`) subscribes to the same bus and prints a compact line per lifecycle event; `runConsole` is a thin wrapper that starts the runtime and waits.
- `Handle` (`handle.go`) is the public control surface: `Wait`, `Done`, `Cancel`, `Results`, `State`, `Events`. One implementation (`runHandle`) serves both modes.

## UI Model & Rendering

- The Bubble Tea `model` (`model.go`) mirrors controller state. It consumes the `tea.Msg` stream produced by the event bridge (`forwardEvents`) and updates task logs, progress bars, and statuses. A one-second `tickMsg` loop keeps spinners (derived from wall-clock time) and the elapsed timer fresh between controller events.
- Keyboard handlers allow quitting, navigation, log scrolling (`g`/`G`), and follow-mode toggling.
- `View` composes: a header row (title plus status counters and elapsed time), a split-pane body (task list with per-task percentage/duration meta, log viewport, progress panel), a status bar (custom renderer or a built-in overall-progress footer with key hints), and an exit prompt.
- Log content is styled with `Theme.Log` and only re-set when it changes, so manual scrolling is not disrupted by periodic ticks.
- Layout routines adjust widths, heights, and progress bar width dynamically, respecting `MaxHeight` and theme styles.
- Summary data feeds the status bar renderers (`updateSummary`).

## Console Mode

- Even without TUI, the same controller and event bus drive execution. `startConsoleRuntime` subscribes a console loop to the bus and prints concise markers for task lifecycle events, including progress percentages and failure reasons; `runConsole` starts it and waits.
- It guarantees the controller shuts down cleanly and propagates aggregated errors (`*StepError` joined).

## Prompter Infrastructure

- A pluggable `Prompter` interface (`prompter.go`) is available to tasks and integrations.
- The default implementation presents numbered menus on stdin/stdout and supports both numeric and textual selection.
- Global accessors allow overriding the default or attaching a prompter to a specific context, while `PromptSelect` respects the context-scoped prompter.

## Auxiliary Infrastructure

- `captureTaskOutput` temporarily redirects `os.Stdout` and `os.Stderr` into pipes, streaming lines back into controller events while guarding against concurrent redirection.
- Messaging types (started, output, progress, finished, diagnostics, executor status) are defined in `messages.go` and drive both UI and console rendering.
- `taskStatus` in `status.go` standardizes state transitions.
- A global `Runner` interface and `SetRunner` allow swapping implementations, which the Cobra helpers consult (`runner.go`).
- `AttachSteps`, `AttachToCommand`, and `AttachPipelineToCommand` decorate Cobra commands, resolve specs from providers, and hand them to the current runner before invoking original `RunE` handlers (`cobra.go`).

## Examples

- `examples/pipeline` demonstrates a themed end-to-end pipeline with `huh` questions, custom theme, status bar, and typed keys.
- `examples/console` shows a console-only flow with logging and JSON output.
- `examples/cobra` illustrates Cobra command wiring that mixes steps and interactive approval paths.
