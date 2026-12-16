package clui

import (
	"context"
	"fmt"
)

// Pipeline offers a fluent API for assembling sequential steps and questions.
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

// Sequence is an alias for NewPipeline that reads nicely at call sites.
func Sequence(steps ...Step) *Pipeline {
	return NewPipeline(steps...)
}

// Steps returns a defensive copy of the pipeline steps.
func (p *Pipeline) Steps() []Step {
	if p == nil {
		return nil
	}
	cp := make([]Step, len(p.steps))
	copy(cp, p.steps)
	return cp
}

// Specs converts the pipeline into TaskSpecs ready for execution.
func (p *Pipeline) Specs() ([]TaskSpec, error) {
	if p == nil {
		return nil, nil
	}
	return stepsToSpecs(p.steps)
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

// Step defines and appends a new Step using the builder-style helpers.
func (p *Pipeline) Step(id string, run StepFunc, opts ...StepOption) *Pipeline {
	if p == nil {
		return p
	}
	return p.Add(NewStep(id, run, opts...))
}

// Question appends a QuestionSpec to the pipeline.
func (p *Pipeline) Question(spec QuestionSpec) *Pipeline {
	if p == nil {
		return p
	}
	return p.Add(StepQuestion(spec))
}

// Ask appends an interactive question to the pipeline. It is a shorter alias
// for Question that reads well on the happy path:
//
//	p.Ask(clui.Confirm("approve", "Approval", approvalKey, "Ship it?", true))
func (p *Pipeline) Ask(spec QuestionSpec) *Pipeline {
	return p.Question(spec)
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
	return startRuntime(ctx, plan.Specs(), applyOptions(opts))
}

// Run executes the pipeline using the underlying RunSteps helper.
func (p *Pipeline) Run(ctx context.Context, opts ...Option) error {
	if p == nil {
		return RunSteps(ctx, nil, opts...)
	}
	return RunSteps(ctx, p.steps, opts...)
}

// Run builds and executes a pipeline in one call.
func Run(ctx context.Context, build func(*Pipeline), opts ...Option) error {
	p := NewPipeline()
	if build != nil {
		build(p)
	}
	return p.Run(ctx, opts...)
}
