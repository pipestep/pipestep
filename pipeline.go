package clui

import (
	"context"
	"fmt"
)

// Pipeline assembles steps and questions. Build one with [NewPipeline],
// declare work with Step/Ask, then execute with [Pipeline.Start] (or the
// package-level [Start] convenience).
type Pipeline struct {
	steps []Step
}

// NewPipeline constructs a Pipeline seeded with optional initial steps.
func NewPipeline(steps ...Step) *Pipeline {
	p := &Pipeline{}
	if len(steps) > 0 {
		p.steps = append(p.steps, steps...)
	}
	return p
}

// Len reports the number of steps in the pipeline.
func (p *Pipeline) Len() int {
	if p == nil {
		return 0
	}
	return len(p.steps)
}

// Add appends a preconstructed Step to the pipeline.
func (p *Pipeline) Add(step Step) *Pipeline {
	if p == nil {
		return p
	}
	p.steps = append(p.steps, step)
	return p
}

// Step defines and appends a new Step using the builder-style helpers:
//
//	pipeline.Step("build", buildBinaries,
//		clui.StepTitle("Build binaries"),
//		clui.StepNeeds(manifestKey),
//		clui.StepProvides(artifactKey),
//	)
func (p *Pipeline) Step(id string, run StepFunc, opts ...StepOption) *Pipeline {
	if p == nil {
		return p
	}
	return p.Add(NewStep(id, run, opts...))
}

// Ask appends an interactive question to the pipeline:
//
//	pipeline.Ask(clui.Confirm("approve", "Approval", approvedKey, "Ship it?", true))
func (p *Pipeline) Ask(spec QuestionSpec) *Pipeline {
	if p == nil {
		return p
	}
	return p.Add(stepQuestion(spec))
}

// Plan validates the pipeline and returns an executable plan. Wiring mistakes
// — duplicate IDs, dangling dependencies, ambiguous producers, cycles — are
// reported here, before any work starts, instead of hanging at runtime.
// Use [Plan.Render] for a human-readable preview (handy for --dry-run).
func (p *Pipeline) Plan() (*Plan, error) {
	if p == nil {
		return nil, fmt.Errorf("clui: nil pipeline")
	}
	specs, err := stepsToSpecs(p.steps)
	if err != nil {
		return nil, err
	}
	if err := validatePlan(specs); err != nil {
		return nil, err
	}
	return &Plan{specs: specs}, nil
}

// Start validates the pipeline (see [Pipeline.Plan]) and begins execution,
// returning immediately with a [Handle] for waiting, cancelling, observing
// events, and reading results:
//
//	h, err := p.Start(ctx, clui.WithTitle("Release"))
//	if err != nil {
//		return err // validation failed; nothing ran
//	}
//	err = h.Wait()
//	artifact, ok := artifactKey.From(h.Results())
func (p *Pipeline) Start(ctx context.Context, opts ...Option) (Handle, error) {
	plan, err := p.Plan()
	if err != nil {
		return nil, err
	}
	return startRuntime(ctx, plan.specSlice(), applyOptions(opts))
}
