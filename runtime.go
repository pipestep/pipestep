package clui

import (
	"context"
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// RunTasksUI launches the Bubble Tea program and orchestrates execution of TaskSpecs.
func RunTasksUI(ctx context.Context, specs []TaskSpec, opts ...Option) error {
	if len(specs) == 0 {
		return errors.New("clui: no tasks provided")
	}
	return runPipeline(ctx, specs, opts...)
}

// Start validates the pipeline graph and begins execution, returning
// immediately with a [Handle] for waiting, cancelling, observing events, and
// reading results. Validation failures (duplicate IDs, dangling dependencies,
// cycles) are returned here — before any work starts.
//
// The blocking convenience wrapper [Run] is Start followed by Wait.
func Start(ctx context.Context, build func(*Pipeline), opts ...Option) (Handle, error) {
	p := NewPipeline()
	if build != nil {
		build(p)
	}
	return p.Start(ctx, opts...)
}

func runPipeline(ctx context.Context, specs []TaskSpec, opts ...Option) error {
	config := applyOptions(opts)

	if err := validateSpecs(specs); err != nil {
		return err
	}

	h, err := startRuntime(ctx, specs, config)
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
	if config.Prompter == nil {
		config.Prompter = getDefaultPrompter()
	}
	return config
}

// startRuntime wires the engine to a view (Bubble Tea UI or console) and
// starts both. The returned handle observes the run regardless of mode.
func startRuntime(ctx context.Context, specs []TaskSpec, config Options) (Handle, error) {
	if len(specs) == 0 {
		return nil, errors.New("clui: no tasks provided")
	}
	if !config.UseTUI {
		return startConsoleRuntime(ctx, specs, config)
	}
	return startTUIRuntime(ctx, specs, config)
}

func startTUIRuntime(ctx context.Context, specs []TaskSpec, config Options) (*runHandle, error) {
	updateCh := make(chan tea.Msg)
	bus := newEventBus()

	ctrl := newController(ctx, specs, config, updateCh, bus)
	model := newModel(specs, config, updateCh, ctrl)
	program := tea.NewProgram(model, tea.WithContext(ctx))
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
	go forwardEvents(bridgeCh, updateCh, stop, specs)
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
		h.finished <- err
		close(h.done)
	}()
	return h, nil
}

// forwardEvents translates engine events into Bubble Tea messages until the
// event stream closes or the runtime stops.
func forwardEvents(events <-chan Event, out chan<- tea.Msg, stop <-chan struct{}, specs []TaskSpec) {
	index := make(map[string]TaskSpec, len(specs))
	for _, spec := range specs {
		index[spec.ID] = spec
	}
	for ev := range events {
		msg, ok := eventToTeaMsg(ev, index)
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

func eventToTeaMsg(ev Event, index map[string]TaskSpec) (tea.Msg, bool) {
	switch e := ev.(type) {
	case TaskStarted:
		return taskStartedMsg{ID: e.ID, At: e.At, Spec: index[e.ID], Reason: e.Reason}, true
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

func validateSpecs(specs []TaskSpec) error {
	ids := make(map[string]struct{}, len(specs))
	for i := range specs {
		spec := &specs[i]
		if spec.ID == "" {
			return fmt.Errorf("clui: task title %q missing ID", spec.Title)
		}
		if _, exists := ids[spec.ID]; exists {
			return fmt.Errorf("clui: duplicate task ID %q", spec.ID)
		}
		if spec.question != nil {
			if err := validateQuestionSpec(spec.question); err != nil {
				return err
			}
		} else if spec.Run == nil {
			return fmt.Errorf("clui: task %q missing Run function", spec.ID)
		}
		if spec.MaxAttempts < 1 {
			spec.MaxAttempts = 1
		}
		ids[spec.ID] = struct{}{}
	}
	return nil
}
