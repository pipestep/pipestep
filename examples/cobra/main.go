package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/pipestep/pipestep"
	"github.com/spf13/cobra"
)

var (
	cobraTargetKey  = pipestep.NewKey[string]("release.target")
	cobraBuildKey   = pipestep.NewKey[string]("release.build")
	cobraApproveKey = pipestep.NewKey[bool]("release.approved")
	cobraSummaryKey = pipestep.NewKey[string]("release.summary")
)

const (
	defaultTarget  = "staging"
	buildDuration  = 350 * time.Millisecond
	deployDuration = 200 * time.Millisecond
)

func main() {
	root := &cobra.Command{
		Use:   "shipper",
		Short: "Ship releases with pipestep and Cobra",
	}

	releaseCmd := &cobra.Command{
		Use:   "release",
		Short: "Build and optionally deploy a release",
	}

	var target string
	var dryRun bool
	releaseCmd.Flags().StringVar(&target, "target", defaultTarget, "deployment target (staging, production, etc.)")
	releaseCmd.Flags().BoolVar(&dryRun, "dry-run", false, "skip the deployment step")

	// Bind builds the pipeline when the command runs (so flags shape it),
	// validates and executes it, then hands control back to Cobra.
	pipestep.Bind(releaseCmd, func(cmd *cobra.Command, args []string) (*pipestep.Pipeline, error) {
		pipeline := pipestep.NewPipeline()
		pipeline.Step("config", configureFromFlags(target, dryRun),
			pipestep.StepTitle("Prepare"),
			pipestep.StepProvides(cobraTargetKey, cobraSummaryKey),
		)
		pipeline.Step("build", buildRelease,
			pipestep.StepTitle("Build"),
			pipestep.StepNeeds(cobraTargetKey),
			pipestep.StepProvides(cobraBuildKey),
		)
		pipeline.Ask(pipestep.Confirm(
			"approve",
			"Deploy Confirmation",
			cobraApproveKey,
			"Deploy the freshly built artifact?",
			!dryRun,
			pipestep.ConfirmDescription("Skip this step to keep the build for later."),
		))
		pipeline.Step("deploy", deployRelease(dryRun),
			pipestep.StepTitle("Deploy"),
			pipestep.StepNeeds(cobraBuildKey, cobraTargetKey, cobraApproveKey),
		)
		return pipeline, nil
	}, pipestep.WithTitle("Cobra Release Pipeline"))

	root.AddCommand(releaseCmd)

	if err := root.Execute(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func configureFromFlags(target string, dryRun bool) pipestep.StepFunc {
	return func(ctx context.Context, step *pipestep.StepContext) error {
		cobraTargetKey.Set(step, target)
		cobraSummaryKey.Set(step, fmt.Sprintf("release target: %s", target))
		step.Info("resolved target flag")
		if dryRun {
			step.Warn("dry run enabled, deployment will be skipped")
		}
		step.Success("configuration ready")
		return nil
	}
}

func buildRelease(ctx context.Context, step *pipestep.StepContext) error {
	target := cobraTargetKey.MustFromStep(step)
	step.Info("building release package")
	time.Sleep(buildDuration)
	artifact := fmt.Sprintf("release-%s-%d", target, time.Now().UnixMilli())
	step.Success("build completed")
	cobraBuildKey.Set(step, artifact)
	step.Info(fmt.Sprintf("artifact: %s", artifact))
	return nil
}

func deployRelease(dryRun bool) pipestep.StepFunc {
	return func(ctx context.Context, step *pipestep.StepContext) error {
		if dryRun {
			step.Warn("deployment skipped (dry run)")
			return nil
		}
		target := cobraTargetKey.MustFromStep(step)
		artifact := cobraBuildKey.MustFromStep(step)
		approved := cobraApproveKey.MustFromStep(step)
		if !approved {
			step.Warn("deployment canceled by user")
			return nil
		}
		step.Info(fmt.Sprintf("deploying %s to %s", artifact, target))
		time.Sleep(deployDuration)
		step.Success("deployment finished")
		return nil
	}
}
