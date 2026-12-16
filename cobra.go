package pipestep

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Bind wires a Cobra command to a pipestep pipeline. When the command runs, the
// builder is called to produce the pipeline (so flags and args can shape it),
// the pipeline is validated and executed, and the command's original RunE —
// if it had one — runs afterwards:
//
//	pipestep.Bind(cmd, func(cmd *cobra.Command, args []string) (*pipestep.Pipeline, error) {
//		p := pipestep.NewPipeline()
//		p.Step("build", buildFn, pipestep.StepProvides(artifactKey))
//		return p, nil
//	})
//
// Pipeline construction errors are reported before anything runs; execution
// errors are the run's aggregated error (*StepError joined).
func Bind(cmd *cobra.Command, build func(*cobra.Command, []string) (*Pipeline, error), opts ...Option) {
	if build == nil {
		panic("pipestep: Bind requires a pipeline builder")
	}
	originalRunE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		p, err := build(cmd, args)
		if err != nil {
			return fmt.Errorf("pipestep: build pipeline: %w", err)
		}
		h, err := p.Start(cmd.Context(), opts...)
		if err != nil {
			return err
		}
		if err := h.Wait(); err != nil {
			return err
		}
		if originalRunE != nil {
			return originalRunE(cmd, args)
		}
		return nil
	}
}
