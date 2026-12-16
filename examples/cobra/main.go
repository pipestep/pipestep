package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/clui/clui"
	"github.com/spf13/cobra"
)

var (
	cobraTargetKey  = clui.NewKey[string]("release.target")
	cobraBuildKey   = clui.NewKey[string]("release.build")
	cobraApproveKey = clui.NewKey[bool]("release.approved")
	cobraSummaryKey = clui.NewKey[string]("release.summary")
)

const (
	defaultTarget  = "staging"
	buildDuration  = 350 * time.Millisecond
	deployDuration = 200 * time.Millisecond
)

func main() {
	root := &cobra.Command{
		Use:   "shipper",
		Short: "Ship releases with CLUI and Cobra",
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
	clui.Bind(releaseCmd, func(cmd *cobra.Command, args []string) (*clui.Pipeline, error) {
		pipeline := clui.NewPipeline()
		pipeline.Step("config", configureFromFlags(target, dryRun),
			clui.StepTitle("Prepare"),
			clui.StepDescription("Resolve flags and defaults before starting."),
			clui.StepProvides(cobraTargetKey, cobraSummaryKey),
		)
		pipeline.Step("build", buildRelease,
			clui.StepTitle("Build"),
			clui.StepNeeds(cobraTargetKey),
			clui.StepProvides(cobraBuildKey),
		)
		pipeline.Ask(clui.Confirm(
			"approve",
			"Deploy Confirmation",
			cobraApproveKey,
			"Deploy the freshly built artifact?",
			!dryRun,
			clui.ConfirmDescription("Skip this step to keep the build for later."),
		))
		pipeline.Step("deploy", deployRelease(dryRun),
			clui.StepTitle("Deploy"),
			clui.StepNeeds(cobraBuildKey, cobraTargetKey, cobraApproveKey),
		)
		return pipeline, nil
	}, clui.WithTitle("Cobra Release Pipeline"))

	root.AddCommand(releaseCmd)

	if err := root.Execute(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func configureFromFlags(target string, dryRun bool) clui.StepFunc {
	return func(ctx context.Context, step *clui.StepContext) error {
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

func buildRelease(ctx context.Context, step *clui.StepContext) error {
	target := cobraTargetKey.MustFromStep(step)
	step.Info("building release package")
	time.Sleep(buildDuration)
	artifact := fmt.Sprintf("release-%s-%d", target, time.Now().UnixMilli())
	step.Success("build completed")
	cobraBuildKey.Set(step, artifact)
	step.Info(fmt.Sprintf("artifact: %s", artifact))
	return nil
}

func deployRelease(dryRun bool) clui.StepFunc {
	return func(ctx context.Context, step *clui.StepContext) error {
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
