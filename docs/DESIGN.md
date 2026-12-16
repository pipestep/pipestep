# pipestep Design — Target Architecture

Status: **phases 1–2 complete, phase 3 partial** (see "Status update" below) · Date: 2026-12-15 · Complements `docs/ARCHITECTURE.md` (which describes the current code).

## Status update (2026-12-15)

Implemented as designed: event-driven engine (`eventBus` + domain `Event`s; TUI/console are subscribers), `Plan`/`Start`/`Handle` with strict graph validation, typed results escaping the run (`Key.From(handle.Results())`), `*StepError`, `NewRunner` (value, no globals), per-step timeouts, `NewTestStepContext`, question aliases (`Confirm`/`Text`/`SelectQuestion`).

Deviations and decisions:

- **Legacy removed, not deprecated.** Nothing consumes the old API yet, so `RunSteps`, `RunTasksUI`, `Pipeline.Run`, `Sequence`, `TaskSpec`/`TaskRunner`/`TaskInputs`/`TaskReporter`/`ResultBuilder` (now private `taskSpec`), all string-key APIs, `StepNeedsKeys`/`StepProvidesKeys` (consolidated into typed `StepNeeds`/`StepProvides`), `QuestionTask`/`StepQuestion`, `SetRunner`, `SetDefaultPrompter`, `PromptSelect`, `MustKey`, and the `StepAs*`/`StepGetKey` family were deleted outright. No deprecation window.
- **Cobra binding stays in the root package** as a single `Bind(cmd, build, opts...)` — not a `cobra/` subpackage (yet). Moving it later is a pure file move if Cobra-optional imports ever matter.
- **Engine stays in the root package** — no `internal/engine` split. The event bus already decouples engine from views; the subpackage move can happen later without public API changes.
- **Unused surface trimmed.** The whole `Prompter` mechanism (`Prompter`, `NewStdPrompter`, `WithPrompter`, context plumbing) was deleted — nothing ever consumed it since `PromptSelect` went away. Also removed: step/question `description` plumbing (never rendered), dead event payload fields (`RunStarted.At`, `TaskStarted.Reason`, `TaskFinished.Duration`), `taskStatus.String`, `Pipeline.Len`, `Key.String`, the `NewPipeline` variadic seed, `Runner.Start` (Run-only now), writer context plumbing (`ContextWithWriter`/`WriterFromContext` — the writer is passed directly; inject via `WithConsoleWriter`), `DefaultConsoleWriter`, `Theme.Question.Description`/`Answer`, and write-only `taskWrapper.result`/`err` fields.
- Open question 2 resolved: `taskSpec` is internal.

Still open (phase 3 remainder): output capture opt-in flip (§5.7 — capture is still default-on under a global mutex), `WithUI`/auto-TTY detection, `Observer`/`WithObserver`, `Handle.Answer` + scripted question paths, `RecordRunner`, `step.Skip`/`Logf`/`io.Writer`, `WithDryRun` (use `Plan().Render()` for now), runtime `Produces` strictness (declared-but-unset keys), question inline/detached path unification, `v2` tag decision.

---

This document proposes where `pipestep` should go if we redesigned it from scratch, and — because the current library works — how to get there incrementally without breaking users. The primary design constraint is the intended consumer: the `pf` CLI (`X:/git/pf`), which is dependency-injected (`samber/do`), mock-tested, still on Charm v1, and owns its own terminal.

---

## 1. Goals

1. **One obvious way** to declare and run a pipeline. A new user should learn ~5 symbols: `New`, `Step`, `Ask`, `Start`, `Option`.
2. **Fail fast.** Wiring mistakes (typo'd keys, cycles, duplicate IDs) are errors at start time, not a run that hangs.
3. **Results escape the run.** Callers can read typed outputs after completion.
4. **Testable and embeddable.** No globals, no process-wide terminal theft, no hard Bubble Tea dependency in the execution path.
5. **Views are pluggable.** TUI, console, and (future) JSON/CI output are thin adapters over one engine.

## Non-goals

- Not a general workflow engine: no persistence, no resume-after-crash, no distributed workers.
- Not a logging framework; pipestep renders per-step output, it does not replace the host app's logger.
- Not a replacement for the host app's terminal ownership rules — `pipestep` yields the terminal when it is not driving the UI.

---

## 2. What the current design gets right (keep)

- Fluent `Step`/`Pipeline` builder with per-step options.
- Typed `Key[T]` for data passed between steps.
- Dependency graph via consumed/produced keys (a mini-Make/Tekton model).
- TUI + console duality driven by the same execution core.
- `huh`-backed interactive questions.
- Sequential and parallel scheduling, retries, groups, continue-on-error.

None of this needs to be thrown away. The problems are structural, not conceptual.

---

## 3. Problems with the current design

| # | Problem | Evidence |
|---|---------|----------|
| 1 | **Nine entry points** to start work: `Run`, `RunSteps`, `RunTasksUI`, `NewPipeline`, `Sequence`, `NewStep`, `AttachSteps`, `AttachToCommand`, `AttachPipelineToCommand` — plus alias duplication (`MustKey` = `NewKey`, `StepGetKey` ≈ `StepAsKey`, `StepMustGetKey` ≈ `StepMustAsKey`, `Sequence` = `NewPipeline`). | `pipeline.go`, `steps.go`, `runtime.go`, `cobra.go` |
| 2 | **Graph is not validated until runtime.** A typo'd `Needs` key leaves the task in `taskReady` forever; the run hangs until Ctrl+C with a single diagnostic line. | `controller.go` `maybeStartSequential`/`maybeStartParallel` |
| 3 | **Results are trapped.** `Run` returns only `error`; the result store is internal and unreachable after the run. Half the value of a pipeline (artifact paths, changelist numbers, build URLs) is inaccessible. | `runtime.go`, `store.go` |
| 4 | **Process-wide stdout/stderr capture under a global mutex**, held for the *entire task run*. Consequences: (a) it fights Bubble Tea rendering; (b) **Parallel mode is effectively serialized** — only one task can hold the capture lock at a time; (c) unsafe to embed in apps that own the terminal. | `capture.go` |
| 5 | **Global mutable state**: `SetRunner`, `SetDefaultPrompter`, default writer. Fights DI-based apps and forces restore-func dances in tests. | `runner.go`, `prompter.go` |
| 6 | **The engine speaks `tea.Msg`.** The controller pushes Bubble Tea messages; console mode is a second consumer of the same messages; questions entangle with the program via `ReleaseTerminal`/`RestoreTerminal`/`ClearScreen` ping-pong. The engine cannot be tested or reused without a terminal. | `controller.go`, `runtime.go`, `console_runner.go`, `inline_question.go` |
| 7 | **Questions have two execution modes** (inline huh form vs. detached with UI pause/resume). Two code paths, two failure modes, one mental model tax. | `controller.go` `runQuestion`/`executeQuestion` |
| 8 | Minor: spinner ticks at 1 s (slideshow); unbuffered update channel lets a slow UI stall tasks; no per-step timeout; no skip/conditional steps; no auto-TTY detection; `Options` mixes execution, presentation, and service concerns. | `model.go`, `controller.go`, `options.go` |

---

## 4. Target architecture

One core idea: **the engine is a pure value-object library; every UI is a subscriber to domain events.**

```
                 ┌────────────────────────────────────────────┐
                 │  pipestep (root package — public facade)       │
                 │  Key, Step, Pipeline, Plan, Handle,        │
                 │  Events, Options, Run/Start sugar          │
                 └───────────────┬────────────────────────────┘
                                 │ adapts to
        ┌────────────────────────┼─────────────────────────┐
        ▼                        ▼                         ▼
┌───────────────┐      ┌──────────────────┐      ┌──────────────────┐
│ internal/engine│     │  internal/tui    │      │ internal/console │
│ scheduler,     │◄────►  bubbletea view  │      │ console view     │
│ state machine, │      │ (subscribes to  │      │ (subscribes to   │
│ result store,  │      │  events)        │      │  events)         │
│ events         │      └──────────────────┘      └──────────────────┘
│ (no charm deps)│
└───────────────┘
        ▲
        │ optional, separate module path
┌───────┴────────┐
│ cobra/ binding │   (not imported by users who don't use Cobra)
└────────────────┘
```

**Dependency rule:** `internal/engine` imports nothing from Charm, huh, or Cobra. `internal/tui` and `internal/console` import the engine (and only the root facade's public types). The root package wires engine → view. The engine is testable with no terminal, no TTY, and no UI dependency.

### 4.1 Engine

The engine owns: the task graph, the state machine (`Pending → Ready → Running → Success/Failed/Skipped/Canceled`), the result store, retries, groups, continue-on-error, cancellation, and per-step timeouts. It emits events and accepts answers to prompts. It does not know what a terminal is.

Scheduling stays as-is conceptually (sequential = declaration order, one at a time; parallel = start everything whose deps are satisfied), with two changes:

- The graph is **validated before the first task starts** (§5.3).
- The event channel is **buffered** (e.g. 256) with a coalescing policy for log lines, so a slow UI cannot stall task execution. Log capacity per step stays configurable; when over capacity, drop oldest with a marker rather than blocking.

### 4.2 Events

```go
// Public event types (root package aliases or definitions; engine emits them).
type Event interface{ isEvent() }

type RunStarted struct{ At time.Time }
type StepStarted struct{ ID, Title string; Attempt int }
type StepProgress struct{ ID string; Percent float64; Note string }
type StepLog struct{ ID, Line string }
type StepFinished struct{ ID string; Err error; Attempt int; Duration time.Duration }
type StepSkipped struct{ ID, Reason string }
type PromptRequested struct{ ID, Title, Description string }  // answered via Handle.Answer or view
type RunFinished struct{ Err error; Elapsed time.Duration }
```

Views consume events:

- **TUI view** — a `tea.Model` that translates events to `tea.Msg` (today's `listenCmd` pattern, evolved). Owns all render state: spinners tick at ~100 ms **only while a step is running**; elapsed timer; selection/follow; inline question rendering. The viewport dedupe hacks disappear because the view is a pure function of event-derived state.
- **Console view** — a `range` loop over events printing one line per transition: `✓ build (3.2s)`, `✗ deploy: connection refused`, with per-step log lines gated by verbosity.
- **JSONL view (future, cheap)** — events marshalled one-per-line for CI and tooling. This is the payoff of the event split.

### 4.3 Observability (pf's OpenTelemetry)

Telemetry plugs in without event plumbing:

```go
type Observer interface {
    OnEvent(ev Event)
}
// sugar:
func ObserverFunc(fn func(Event)) Observer

p.Start(ctx, pipestep.WithObserver(pipestep.ObserverFunc(func(ev pipestep.Event) {
    if done, ok := ev.(pipestep.StepFinished); ok {
        span.SetAttributes(...)
    }
})))
```

The engine invokes the observer synchronously on the event loop; observers must be fast and non-blocking (documented).

---

## 5. Public API

### 5.1 Declaration — one way

```go
p := pipestep.New()

p.Step("deps", syncDependencies)

p.Step("build", buildBinaries,
    pipestep.Title("Build binaries"),
    pipestep.Description("cross-compile for win/linux/darwin"),
    pipestep.Needs(manifestKey),          // typed Key[T] — the only key type
    pipestep.Provides(artifactKey),
    pipestep.Retries(2),
    pipestep.Timeout(5*time.Minute),
    pipestep.OnError(pipestep.Continue),      // pipestep.Fail (default) | pipestep.Continue | pipestep.Skip
)

p.Ask("approve", pipestep.Confirm("Deploy to production?", pipestep.DefaultYes()))
```

- `StepFunc` stays `func(ctx context.Context, step *pipestep.StepContext) error`.
- `TaskSpec`, `TaskRunner`, `TaskInputs`, `RunSteps`, `RunTasksUI` become **internal** (the low-level layer was never the documented path; parallel scheduling is an `Option`, not a TaskSpec feature).
- `StepContext` keeps `Logf`, `Info`, `Success`, `Warn`, `Error`, `InfoJSON`, `Progress`, and gains `Writer() io.Writer` (pass to third-party libraries that print) and `Skip(reason string) error`.
- Questions are steps (§5.6).

### 5.2 Keys and data flow

```go
var manifestKey = pipestep.NewKey[string]("build.manifest")
var artifactKey = pipestep.NewKey[[]byte]("build.artifact")

// inside a step:
artifactKey.Set(step, payload)
manifest, ok := manifestKey.From(step)

// after the run:
if artifact, ok := artifactKey.From(handle.Results()); ok { ... }
```

- String-key APIs (`StepNeeds("...")`, `step.Set("k", v)`, `StepAs[T]`, `StepMustAs[T]`) are **deprecated**, then removed. Typed keys are the single vocabulary; the compiler catches read/write type mismatches.
- `Produces` declarations become **checked**: after a step finishes, any declared-but-unset key is a step error (`declared "build.artifact" but never set it`) — or a warning in lenient mode. This closes the "advisory Produces" loophole.

### 5.3 Plan — validate before you run

```go
plan, err := p.Plan()
if err != nil {
    // pipestep: step "build" needs key "build.manifes" — no step provides it.
    // Did you mean "build.manifest"?
    return err
}
fmt.Print(plan.Render())
// deps → build → approve → deploy
```

`Plan` validates: duplicate IDs, empty IDs, missing `Run`, **cycles**, **dangling `Needs`** (with did-you-mean suggestions via edit distance), group sanity. `Start` always plans first. `--dry-run` support falls out: `pipestep.WithDryRun(true)` prints the plan and executes nothing — genuinely useful for pf's Perforce workflows.

### 5.4 Start / Handle / Results

```go
h, err := p.Start(ctx,
    pipestep.WithTitle("Release"),
    pipestep.WithUI(pipestep.UIAuto),
)
if err != nil {
    return err // validation/config errors surface here, before anything runs
}

err = h.Wait() // blocks; returns joined, typed step errors
if err != nil {
    var stepErr *pipestep.StepError
    if errors.As(err, &stepErr) {
        log.Printf("step %q failed: %v", stepErr.ID, stepErr.Err)
    }
}

artifact, ok := artifactKey.From(h.Results())
```

```go
type Handle interface {
    Wait() error                 // block until finished; nil on full success
    Done() <-chan struct{}       // closed on completion
    Cancel()                     // cancel running + pending steps
    Results() Results            // readable after Wait (and during, for completed steps)
    Events() <-chan Event        // buffered; closed when the run finishes
    State() State                // pollable snapshot (counts, elapsed, per-step status)
    Answer(promptID string, value any) error  // programmatic prompt answers (tests!)
}
```

- `Wait` returns `errors.Join` of `*StepError{ID, Title, Err}`; `context.Canceled` from user-initiated cancel is not an error (same semantics as today, but typed).
- Panics inside steps are recovered with the **stack preserved** in the `StepError`.
- Blocking sugar stays: `pipestep.Run(ctx, build, opts...)` = `Start` + `Wait`.

### 5.5 Runner as a value — no globals

```go
type Runner interface {
    Start(ctx context.Context, p *Pipeline, opts ...Option) (Handle, error)
    Run(ctx context.Context, p *Pipeline, opts ...Option) error
}

func NewRunner(opts ...Option) Runner   // instance-based; options apply as defaults
```

- Package-level `Run`/`Start` use a lazily created default runner. Convenience stays, but globals go: `SetRunner` and `SetDefaultPrompter` are removed (pf injects `pipestep.Runner` through `samber/do` instead).
- Test double: ship `pipestep.NewRecordRunner()` — a runner that executes steps but records events and skips the UI. pf's mock-heavy `Progresser` tests become runner + step-level unit tests.
- Unit-test steps directly: `sc := pipestep.NewTestStepContext(seed...)` exposes a public constructor (today `newStepContext` is internal).

### 5.6 Questions are steps

One representation, one code path. `p.Ask(id, question)` appends a step whose *view* renders it:

- **TUI:** render the huh form inline in the main program (the existing `inline_question.go` machinery — keep it, it's good).
- **Console/headless:** read stdin.
- **Tests / automation:** `handle.Answer(id, value)` or `pipestep.WithPrompter(...)` for scripted answers.

The `ReleaseTerminal`/`RestoreTerminal`/`ClearScreen` detached path is **deleted**. The engine emits `PromptRequested` and blocks that step until answered; it never touches the terminal itself.

### 5.7 Logging and output capture — explicit by default

Today's default (silently redirect `os.Stdout`/`os.Stderr` process-wide) is inverted:

```go
// default: explicit writers, safe in parallel mode, safe to embed
step.Logf("uploading %d bytes", n)
step.Writer()          // io.Writer to hand to third-party libraries
step.Progress(0.42, "uploading")

// opt-in escape hatch for legacy fmt.Println code:
pipestep.WithOutputCapture()   // documented: incompatible with Parallel mode; host app must yield stdout
```

This removes the capture mutex entirely from the default path (fixing the hidden parallel-mode serialization), and makes pipestep a good citizen inside pf, which owns its terminal and logging.

### 5.8 Options — grouped by concern

```go
// Engine:    WithExecutionMode, WithLogCapacity, WithStepTimeout (default), WithDryRun
// View:      WithTitle, WithUI(UITUI|UIConsole|UIAuto), WithTheme, WithStatusBar,
//            WithAutoExit, WithMaxHeight, WithAltScreen
// Services:  WithPrompter, WithObserver, WithOutputCapture
```

`WithUI(UIAuto)` (new default): pick TUI when stdout is a TTY, console otherwise. pf's CI/headless runs need no flags. `WithStatusBar` may later accept a renderer interface instead of `func(RunSummary) string`; not urgent.

### 5.9 Cobra

One helper, in a `cobra/` subpackage so Cobra is optional:

```go
import pipestep_cobra "github.com/pipestep/pipestep/cobra"

pipestep_cobra.BindSteps(cmd, func(cmd *cobra.Command, args []string) ([]pipestep.Step, error) { ... }, opts...)
```

`AttachToCommand` and `AttachPipelineToCommand` are removed (questions are steps now, so the two-provider signature has no reason to exist). The RunE-wrapping magic is kept inside `BindSteps` only.

---

## 6. Integration story for pf

```go
// wiring (samber/do)
do.Provide(func(i do.Injector) (pipestep.Runner, error) {
    return pipestep.NewRunner(), nil
})

// a pf command becomes declarative
func (s *Shelve) run(ctx context.Context) error {
    p := pipestep.New()
    p.Step("validate", s.validateChangelist)
    p.Step("shelve", s.shelveFiles, pipestep.Provides(shelvedKey), pipestep.Title("Shelve files"))
    p.Step("build", s.waitForTeamCity, pipestep.Needs(shelvedKey),
        pipestep.Title("Wait for TeamCity"), pipestep.Timeout(10*time.Minute))
    p.Step("unshelve", s.unshelve, pipestep.Needs(shelvedKey))

    h, err := p.Start(ctx, pipestep.WithUI(pipestep.UIAuto))
    if err != nil { return err }
    return h.Wait()
}
```

- **DI-native:** `pipestep.Runner` is a value provided through the container; no globals to restore.
- **Testing:** unit-test each step function with `NewTestStepContext`; test command wiring against `NewRecordRunner()` instead of mocking `Progresser` five ways.
- **Terminal coexistence:** pf is on Charm v1 (`github.com/charmbracelet/*`), pipestep on Charm v2 (`charm.land/*`) — different module paths, no go.mod conflict. Only one TUI owns the terminal at a time, which blocking `Start`/`Wait` guarantees.
- **Migration from `Progresser`:** imperative single-shot calls (`StartSpinner`/`StopSpinner`/`WaitAndShowProgressbar`) map to single-step or short pipelines; the mock interface eventually deletes itself.
- **OTel:** `WithObserver` → spans per step, no scraping.

---

## 7. Migration plan (incremental — the current library keeps working throughout)

### Phase 1 — Additive (no breaking changes)

- `Start`/`Handle`/`Results`/`Events`/`State`, `*StepError`, `pipestep.NewRunner`.
- Graph validation at `Start` (cycles, dangling keys, duplicates) + `Plan()` + `plan.Render()` + dry-run.
- Per-step timeouts, `step.Skip`, `step.Writer()`, `step.Logf`.
- `NewTestStepContext`, `NewRecordRunner`.
- Exit criteria: existing tests pass unchanged; new tests cover validation, handle, results, recorder.

### Phase 2 — Prune (deprecate, then remove)

- Deprecate: `Sequence`, `MustKey`, `RunSteps`, `RunTasksUI`, string-key step APIs, `StepGetKey`/`StepMustGetKey`, `AttachToCommand`, `AttachPipelineToCommand`, `SetRunner`, `SetDefaultPrompter`.
- One release cycle of deprecation warnings, then delete. README quickstart rewritten around the 5-symbol path.
- Exit criteria: examples migrated; README documents exactly one happy path.

### Phase 3 — Restructure (internal)

- Controller → `internal/engine` emitting domain events; TUI and console become subscribers.
- Questions unified on the inline path; detached path deleted.
- Output capture becomes opt-in (`WithOutputCapture`); default flip documented in release notes (flag-only first; default change reserved for a tagged v2 if needed).
- Cobra helpers move to `cobra/` subpackage.
- Exit criteria: engine unit-tested without a terminal; `go test ./...` stays fast; manual pass over all three examples.

---

## 8. Open questions (for review)

1. **Capture default flip timing** — opt-in-only from Phase 3, or keep auto-capture on for console mode (where there is no TUI to fight) and opt-in for TUI mode?
2. **`TaskSpec` as escape hatch** — internalize entirely, or keep it exported-but-undocumented for power users? (Proposal: internalize; re-export only if a real need appears.)
3. **JSONL event output** — `WithUI(pipestep.UIJSON)`, an env var (`PIPESTEP_OUTPUT=json`), or a Cobra flag in pf? (Proposal: view type, pf wires the flag.)
4. **Nested pipelines** (a step that runs a sub-pipeline with its own progress) — design for it in the event model now (`StepStarted` carries depth), implement later?
5. **`Produces` strictness** — hard error vs. warning when a declared key is never set? (Proposal: error by default, `pipestep.Lenient(true)` to downgrade.)
6. **Module/versioning** — do Phases 2–3 warrant a `v2` tag, or is the deprecation window enough?

---

## Appendix: current → future API map

| Current | Future |
|---|---|
| `Run(ctx, build, opts...)` | kept (sugar over `Start`) |
| `NewPipeline` / `Sequence` | `New` |
| `RunSteps` / `RunTasksUI` | removed (internal) |
| `TaskSpec` / `TaskRunner` / `TaskInputs` | internal |
| `MustKey` | `NewKey` |
| `StepNeeds("str")` / `step.Set("k", v)` / `StepAs` / `StepMustAs` | typed keys: `pipestep.Needs(key)`, `key.Set`, `key.From` |
| `StepGetKey` / `StepMustGetKey` | removed (use `Key` methods) |
| `p.Question(spec)` / `QuestionTask` / `StepQuestion` | `p.Ask(id, pipestep.Confirm/Text/Select(...))` |
| `SetRunner` / `SetDefaultPrompter` | `NewRunner` / `WithPrompter` |
| `AttachSteps` | `cobra.BindSteps` |
| `AttachToCommand` / `AttachPipelineToCommand` | removed |
| `WithTUI(bool)` | `WithUI(UITUI\|UIConsole\|UIAuto)` |
| — (new) | `Plan`, `Handle`, `Results`, `Events`, `State`, `Answer`, `StepError`, `Observer`, `Timeout`, `Skip`, `Writer`, `Logf`, `DryRun`, `RecordRunner`, `NewTestStepContext` |
