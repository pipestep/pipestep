package pipestep

import (
	"context"
	"fmt"
	"io"
	"os"
)

// startConsoleRuntime wires the engine to the console view and starts both.
// It is the runtime behind WithTUI(false): lifecycle events stream to
// stdout/stderr in a compact, human-friendly format.
func startConsoleRuntime(ctx context.Context, specs []taskSpec, config Options) (*runHandle, error) {
	bus := newEventBus()
	consoleCh := bus.subscribe(256)

	// Grab the writers before the run starts: capture.go swaps os.Stdout
	// and os.Stderr process-wide while each task runs, so evaluating them
	// from the event-loop goroutine could hand the loop a task's capture
	// pipe instead of the real terminal, feeding captured lines back into
	// the console stream.
	stdout, stderr := os.Stdout, os.Stderr

	ctrl := newController(ctx, specs, config, nil, bus)
	go ctrl.Run()

	h := &runHandle{
		ctrl:     ctrl,
		events:   bus.subscribe(256),
		done:     make(chan struct{}),
		finished: make(chan error, 1),
	}

	go func() {
		err := consoleEventLoop(consoleCh, ctrl, stdout, stderr)
		h.finished <- err
		close(h.done)
	}()
	return h, nil
}

// consoleEventLoop prints engine events in a compact, human-friendly format
// until the run finishes, then returns the run error.
func consoleEventLoop(events <-chan Event, ctrl *controller, stdout, stderr io.Writer) error {
	for ev := range events {
		switch e := ev.(type) {
		case TaskStarted:
			label := e.Title
			if label == "" {
				label = e.ID
			}
			_, _ = fmt.Fprintf(stdout, "-> %s started\n", label)
		case TaskLog:
			_, _ = fmt.Fprintf(stdout, "[%s] %s\n", e.ID, e.Line)
		case TaskProgress:
			if e.Note != "" {
				_, _ = fmt.Fprintf(stdout, ".. %s progress: %.0f%% - %s\n", e.ID, e.Percent*100, e.Note)
			} else {
				_, _ = fmt.Fprintf(stdout, ".. %s progress: %.0f%%\n", e.ID, e.Percent*100)
			}
		case TaskFinished:
			state := "done"
			if e.Canceled {
				state = "canceled"
			} else if e.Err != nil {
				state = fmt.Sprintf("failed: %v", e.Err)
			}
			_, _ = fmt.Fprintf(stdout, "=> %s %s\n", e.ID, state)
		case RunFinished:
			if e.Canceled && e.Err != nil {
				_, _ = fmt.Fprintf(stderr, "executor error: %v\n", e.Err)
			} else {
				_, _ = fmt.Fprintln(stdout)
			}
		}
	}
	return ctrl.Result()
}
