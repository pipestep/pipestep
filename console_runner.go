package clui

import (
	"context"
	"fmt"
	"io"
	"os"
)

// runConsole drives a run without the Bubble Tea UI, streaming lifecycle
// events to stdout/stderr. It is the engine behind WithTUI(false).
func runConsole(ctx context.Context, specs []TaskSpec, opts Options) error {
	h, err := startConsoleRuntime(ctx, specs, opts)
	if err != nil {
		return err
	}
	return h.Wait()
}

// startConsoleRuntime wires the engine to the console view and starts both.
func startConsoleRuntime(ctx context.Context, specs []TaskSpec, config Options) (*runHandle, error) {
	bus := newEventBus()
	consoleCh := bus.subscribe(256)

	ctrl := newController(ctx, specs, config, nil, bus)
	go ctrl.Run()

	h := &runHandle{
		ctrl:     ctrl,
		events:   bus.subscribe(256),
		done:     make(chan struct{}),
		finished: make(chan error, 1),
	}

	go func() {
		err := consoleEventLoop(consoleCh, ctrl, os.Stdout, os.Stderr)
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
