package pipestep

import (
	"context"
	"errors"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

// Start validates the pipeline graph and begins execution, returning
// immediately with a [Handle] for waiting, cancelling, observing events, and
// reading results. Validation failures (duplicate IDs, dangling dependencies,
// cycles) are returned here — before any work starts.
func Start(ctx context.Context, build func(*Pipeline), opts ...Option) (Handle, error) {
	p := NewPipeline()
	if build != nil {
		build(p)
	}
	return p.Start(ctx, opts...)
}

// Run validates the pipeline graph, executes it, and blocks until it
// finishes. It is the blocking sugar for Start followed by Wait.
func Run(ctx context.Context, build func(*Pipeline), opts ...Option) error {
	h, err := Start(ctx, build, opts...)
	if err != nil {
		return err
	}
	return h.Wait()
}

// applyOptions builds the effective Options from the defaults and the
// caller-provided overrides.
func applyOptions(opts []Option) Options {
	config := defaultOptions()
	for _, opt := range opts {
		opt(&config)
	}
	return config
}

// startRuntime wires the engine to a view (Bubble Tea UI or console) and
// starts both. The returned handle observes the run regardless of mode.
func startRuntime(ctx context.Context, specs []taskSpec, config Options) (Handle, error) {
	if len(specs) == 0 {
		return nil, errors.New("pipestep: no tasks provided")
	}
	if !config.UseTUI {
		return startConsoleRuntime(ctx, specs, config)
	}
	return startTUIRuntime(ctx, specs, config)
}

func startTUIRuntime(ctx context.Context, specs []taskSpec, config Options) (*runHandle, error) {
	return startTUIRuntimeWithProgram(ctx, specs, config, tea.NewProgram)
}

// startTUIRuntimeWithProgram is startTUIRuntime with an injectable program
// constructor. Tests use it to drive the full TUI runtime — controller, event
// bus, bridge, model, and Bubble Tea program — over piped I/O.
func startTUIRuntimeWithProgram(ctx context.Context, specs []taskSpec, config Options, newProgram func(tea.Model, ...tea.ProgramOption) *tea.Program) (*runHandle, error) {
	updateCh := make(chan tea.Msg)
	bus := newEventBus()

	ctrl := newController(ctx, specs, config, updateCh, bus)
	model := newModel(specs, config, updateCh, ctrl)
	program := newProgram(model, tea.WithContext(ctx))
	ctrl.attachProgram(program)

	h := &runHandle{
		ctrl:     ctrl,
		events:   bus.subscribe(256),
		done:     make(chan struct{}),
		finished: make(chan error, 1),
	}

	// The bridge translates engine events into the tea messages the model
	// already understands; the model itself never sees engine internals.
	bridgeCh := bus.subscribe(512)
	stop := make(chan struct{})
	go forwardEvents(bridgeCh, updateCh, stop)
	go ctrl.Run()

	go func() {
		_, programErr := program.Run()
		close(stop)
		// ensure the controller is brought down if the UI exits first
		ctrl.Cancel()
		err := programErr
		if err == nil {
			err = ctrl.Result()
		}
		// The final report prints to the terminal once the UI is gone:
		// plain output that the terminal scrolls natively. ctrl.Result()
		// above guarantees the run loop has exited, so the results
		// snapshot and the clean-finish flag are final. Printing before
		// h.finished means a returned Wait implies the report is on
		// screen (or in the scrollback).
		if programErr == nil && ctrl.runFinishedCleanly() {
			printFinalReport(os.Stdout, config, ctrl)
		}
		h.finished <- err
		close(h.done)
	}()
	return h, nil
}

// forwardEvents translates engine events into Bubble Tea messages until the
// event stream closes or the runtime stops.
func forwardEvents(events <-chan Event, out chan<- tea.Msg, stop <-chan struct{}) {
	for ev := range events {
		msg, ok := eventToTeaMsg(ev)
		if !ok {
			continue
		}
		select {
		case out <- msg:
		case <-stop:
			return
		}
	}
	close(out)
}

func eventToTeaMsg(ev Event) (tea.Msg, bool) {
	switch e := ev.(type) {
	case TaskStarted:
		return taskStartedMsg{ID: e.ID, At: e.At}, true
	case TaskLog:
		return taskOutputMsg{ID: e.ID, Line: e.Line}, true
	case TaskProgress:
		return taskProgressMsg{ID: e.ID, Percent: e.Percent, Note: e.Note}, true
	case TaskFinished:
		return taskFinishedMsg{ID: e.ID, At: e.At, Result: e.Result, Err: e.Err, Canceled: e.Canceled}, true
	case TaskDiagnostic:
		return scheduleDiagnosticsMsg{TaskID: e.ID, Message: e.Message}, true
	case RunFinished:
		if e.Canceled {
			return executorErroredMsg{Err: e.Err}, true
		}
		return executorFinishedMsg{}, true
	default:
		// RunStarted and unknown events have no UI counterpart.
		return nil, false
	}
}

func validateSpecs(specs []taskSpec) error {
	ids := make(map[string]struct{}, len(specs))
	for i := range specs {
		spec := &specs[i]
		if spec.id == "" {
			return fmt.Errorf("pipestep: task title %q missing ID", spec.title)
		}
		if _, exists := ids[spec.id]; exists {
			return fmt.Errorf("pipestep: duplicate task ID %q", spec.id)
		}
		if spec.question != nil {
			if err := validateQuestionSpec(spec.question); err != nil {
				return err
			}
		} else if spec.run == nil {
			return fmt.Errorf("pipestep: task %q missing Run function", spec.id)
		}
		if spec.maxAttempts < 1 {
			spec.maxAttempts = 1
		}
		ids[spec.id] = struct{}{}
	}
	return nil
}
