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

func runPipeline(ctx context.Context, specs []TaskSpec, opts ...Option) error {
	config := defaultOptions()
	for _, opt := range opts {
		opt(&config)
	}
	if config.Prompter == nil {
		config.Prompter = getDefaultPrompter()
	}

	if err := validateSpecs(specs); err != nil {
		return err
	}

	if !config.UseTUI {
		return runConsole(ctx, specs, config)
	}

	updateCh := make(chan tea.Msg)
	ctrl := newController(ctx, specs, config, updateCh)
	model := newModel(specs, config, updateCh, ctrl)

	program := tea.NewProgram(model, tea.WithContext(ctx))
	ctrl.attachProgram(program)

	go ctrl.Run()

	_, programErr := program.Run()

	// ensure controller is brought down if the UI exits first
	ctrl.Cancel()
	controllerErr := ctrl.Result()

	if programErr != nil {
		return programErr
	}
	return controllerErr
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
