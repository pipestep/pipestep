package pipestep

import (
	"context"
	"errors"
	"testing"

	"github.com/spf13/cobra"
)

func TestBindRunsPipelineBeforeOriginalRunE(t *testing.T) {
	greeting := NewKey[string]("cobra.greeting")

	var order []string
	cmd := &cobra.Command{
		Use: "greet",
		RunE: func(cmd *cobra.Command, args []string) error {
			order = append(order, "original")
			return nil
		},
	}

	writer := &recordingWriter{}
	Bind(cmd, func(cmd *cobra.Command, args []string) (*Pipeline, error) {
		p := NewPipeline()
		p.Step("hello", func(ctx context.Context, sc *StepContext) error {
			greeting.Set(sc, "hi")
			sc.Info("greeted")
			order = append(order, "step")
			return nil
		}, StepProvides(greeting))
		return p, nil
	}, WithTUI(false), WithConsoleWriter(writer))

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute error: %v", err)
	}
	if len(order) != 2 || order[0] != "step" || order[1] != "original" {
		t.Fatalf("expected step before original RunE, got %v", order)
	}
	if len(writer.info) == 0 || writer.info[0] != "greeted" {
		t.Fatalf("pipeline options not applied: %#v", writer.info)
	}
}

func TestBindSurfacesRunErrors(t *testing.T) {
	cmd := &cobra.Command{Use: "fail"}
	Bind(cmd, func(cmd *cobra.Command, args []string) (*Pipeline, error) {
		p := NewPipeline()
		p.Step("bad", func(ctx context.Context, sc *StepContext) error {
			return errors.New("boom")
		})
		return p, nil
	}, WithTUI(false))

	err := cmd.Execute()
	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("expected *StepError, got %v", err)
	}
	if stepErr.ID != "bad" {
		t.Fatalf("expected failing step %q, got %q", "bad", stepErr.ID)
	}
}

func TestBindBuilderErrorsPropagate(t *testing.T) {
	cmd := &cobra.Command{Use: "build-fail"}
	sentinel := errors.New("bad flags")
	Bind(cmd, func(cmd *cobra.Command, args []string) (*Pipeline, error) {
		return nil, sentinel
	}, WithTUI(false))

	err := cmd.Execute()
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected builder error to propagate, got %v", err)
	}
}
