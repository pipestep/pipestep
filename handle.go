package pipestep

// Handle provides access to a running — or finished — pipeline execution.
// It is returned by [Pipeline.Start] and [Start]; the blocking [Run] helper
// is simply Start followed by Wait.
//
// A Handle is safe for concurrent use.
type Handle interface {
	// Wait blocks until the run finishes and returns its error: nil on full
	// success, otherwise an errors.Join containing one *StepError per failed
	// step (user-initiated cancellation is not an error). In TUI mode with
	// auto-exit disabled, Wait also returns when the user dismisses the UI.
	Wait() error

	// Done returns a channel that is closed when the run finishes. It does
	// not carry the error; call Wait for that.
	Done() <-chan struct{}

	// Cancel requests cancellation of the run. Running steps receive a
	// canceled context; pending steps never start.
	Cancel()

	// Results returns the values produced so far. The returned map is a
	// snapshot and is safe to read while the run continues; typed access is
	// available through Key.From and Key.MustFrom.
	Results() TaskResult

	// State returns a snapshot of run progress (counts and elapsed time).
	State() RunSummary

	// Events returns a buffered stream of lifecycle events (RunStarted,
	// TaskStarted, TaskProgress, TaskLog, TaskFinished, RunFinished, ...).
	// The channel is closed when the run ends. If the consumer falls behind,
	// events are dropped rather than stalling the run — treat this as a
	// best-effort observability tap, not a durable log.
	Events() <-chan Event
}

// runHandle is the concrete Handle implementation shared by the TUI and
// console runtimes.
type runHandle struct {
	ctrl     *controller
	events   <-chan Event
	done     chan struct{}
	finished chan error
}

func (h *runHandle) Wait() error {
	return <-h.finished
}

func (h *runHandle) Done() <-chan struct{} {
	return h.done
}

func (h *runHandle) Cancel() {
	h.ctrl.Cancel()
}

func (h *runHandle) Results() TaskResult {
	return h.ctrl.Results()
}

func (h *runHandle) State() RunSummary {
	return h.ctrl.Summary()
}

func (h *runHandle) Events() <-chan Event {
	return h.events
}
