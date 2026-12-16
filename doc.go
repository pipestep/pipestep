// Package pipestep is a small pipeline runner for polished terminal workflows.
//
// A pipeline is a graph of [Step]s wired together with typed [Key]s: each
// step declares the keys it needs and the keys it provides, and the graph is
// validated before anything runs — typos, cycles, and duplicate producers
// fail fast with readable errors instead of hangs. Steps share data through
// a result store, and results escape the run: read typed values afterwards
// with Key.From(Handle.Results()).
//
// A run renders live in a Bubble Tea TUI, or as plain console output when
// WithTUI(false) is set — both views subscribe to the same event stream, so
// behavior is identical. Interactive questions ([Confirm], [Text],
// [SelectQuestion], or a raw [HuhQuestion] form) interleave with automated
// steps and produce typed results like any other work.
//
// The core vocabulary is small:
//
//   - [Pipeline]: assemble work with [Pipeline.Step] and [Pipeline.Ask].
//   - [Step]: one unit of work — an ID, a function, and typed needs/provides.
//   - [Key]: a typed identifier steps agree on for shared data.
//   - [Plan]: the validated graph; [Plan.Render] prints a dry-run preview.
//   - [Handle]: the running pipeline — Wait, Cancel, Results, Events.
//
// Blocking sugar for the common case:
//
//	err := pipestep.Run(ctx, func(p *pipestep.Pipeline) {
//		p.Step("process", func(ctx context.Context, step *pipestep.StepContext) error {
//			return nil
//		}, pipestep.StepTitle("Process input"))
//	}, pipestep.WithTitle("My Pipeline"))
//
// For full control, [Start] validates the graph and returns a [Handle]
// immediately (observe via Events, cancel, wait, read results). To embed
// pipestep, [NewRunner] returns an injectable runner value with your preferred
// defaults, and [Bind] wires a pipeline into a Cobra command.
//
// Runnable programs live in the examples directory of this module:
//
//	go run github.com/pipestep/pipestep/examples/pipeline
//	go run github.com/pipestep/pipestep/examples/console
//	go run github.com/pipestep/pipestep/examples/handle
//	go run github.com/pipestep/pipestep/examples/cobra
//
// docs/ARCHITECTURE.md maps the current module structure; docs/DESIGN.md
// records the target design and the reasoning behind it.
package pipestep
