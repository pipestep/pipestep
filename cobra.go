package clui

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Bind wires a Cobra command to a CLUI pipeline. When the command runs, the
// builder is called to produce the pipeline (so flags and args can shape it),
// the pipeline is validated and executed, and the command's original RunE —
// if it had one — runs afterwards:
//
//	clui.Bind(cmd, func(cmd *cobra.Command, args []string) (*clui.Pipeline, error) {
//		p := clui.NewPipeline()
//		p.Step("build", buildFn, clui.StepProvides(artifactKey))
//		return p, nil
//	})
//
// Pipeline construction errors are reported before anything runs; execution
// errors are the run's aggregated error (*StepError joined).
func Bind(cmd *cobra.Command, build func(*cobra.Command, []string) (*Pipeline, error), opts ...Option) {
	if build == nil {
		panic("clui: Bind requires a pipeline builder")
	}
	originalRunE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		p, err := build(cmd, args)
		if err != nil {
			return fmt.Errorf("clui: build pipeline: %w", err)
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
