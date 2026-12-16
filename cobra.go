package clui

import (
	"fmt"

	"github.com/spf13/cobra"
)

// TaskProvider returns the set of TaskSpecs to execute for the given Cobra invocation.
type TaskProvider func(cmd *cobra.Command, args []string) ([]TaskSpec, error)

// PipelineProvider returns ordered questions and tasks for the command invocation.
type PipelineProvider func(cmd *cobra.Command, args []string) ([]QuestionSpec, []TaskSpec, error)

// StepProvider returns simplified steps for the given command invocation.
type StepProvider func(cmd *cobra.Command, args []string) ([]Step, error)

// AttachSteps wraps the Cobra command, executing simplified steps.
func AttachSteps(cmd *cobra.Command, provider StepProvider, opts ...Option) {
	if provider == nil {
		panic("clui: StepProvider is nil")
	}
	originalRunE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		steps, err := provider(cmd, args)
		if err != nil {
			return fmt.Errorf("clui: resolve steps: %w", err)
		}
		specs, err := stepsToSpecs(steps)
		if err != nil {
			return err
		}
		if len(specs) == 0 {
			return fmt.Errorf("clui: no steps returned for command %s", cmd.Use)
		}

		runner := currentRunner()
		if runner == nil {
			return fmt.Errorf("clui: no runner configured")
		}
		if err := runner.Run(cmd.Context(), specs, opts...); err != nil {
			return err
		}
		if originalRunE != nil {
			return originalRunE(cmd, args)
		}
		return nil
	}
}

// AttachToCommand wraps the Cobra command, rendering only tasks.
func AttachToCommand(cmd *cobra.Command, provider TaskProvider, opts ...Option) {
	if provider == nil {
		panic("clui: TaskProvider is nil")
	}
	originalRunE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		specs, err := provider(cmd, args)
		if err != nil {
			return fmt.Errorf("clui: resolve tasks: %w", err)
		}
		if len(specs) == 0 {
			return fmt.Errorf("clui: no tasks returned for command %s", cmd.Use)
		}

		runner := currentRunner()
		if runner == nil {
			return fmt.Errorf("clui: no runner configured")
		}
		if err := runner.Run(cmd.Context(), specs, opts...); err != nil {
			return err
		}
		if originalRunE != nil {
			return originalRunE(cmd, args)
		}
		return nil
	}
}

// AttachPipelineToCommand wraps the Cobra command, rendering questions then tasks.
func AttachPipelineToCommand(cmd *cobra.Command, provider PipelineProvider, opts ...Option) {
	if provider == nil {
		panic("clui: PipelineProvider is nil")
	}

	originalRunE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		questions, specs, err := provider(cmd, args)
		if err != nil {
			return fmt.Errorf("clui: resolve pipeline: %w", err)
		}
		if len(specs) == 0 && len(questions) == 0 {
			return fmt.Errorf("clui: no tasks returned for command %s", cmd.Use)
		}

		combined := make([]TaskSpec, 0, len(questions)+len(specs))
		for _, q := range questions {
			combined = append(combined, QuestionTask(q))
		}
		combined = append(combined, specs...)

		runner := currentRunner()
		if runner == nil {
			return fmt.Errorf("clui: no runner configured")
		}
		if err := runner.Run(cmd.Context(), combined, opts...); err != nil {
			return err
		}
		if originalRunE != nil {
			return originalRunE(cmd, args)
		}
		return nil
	}
}
