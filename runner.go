package pipestep

import (
	"context"
)

// Runner executes pipelines. [NewRunner] returns an instance you own — safe
// to inject into dependency containers (samber/do, wire, ...) and to share
// across concurrent tests. There is no global runner.
type Runner interface {
	// Run validates, begins, and blocks until a run finishes.
	Run(ctx context.Context, p *Pipeline, opts ...Option) error
}

type defaultRunner struct {
	defaults []Option
}

// NewRunner returns a Runner that applies the given default options before
// any caller-provided options:
//
//	runner := pipestep.NewRunner(pipestep.WithTitle("PF Pipeline"))
//	do.ProvideValue[pipestep.Runner](container, runner)
func NewRunner(defaults ...Option) Runner {
	return defaultRunner{defaults: append([]Option(nil), defaults...)}
}

func (r defaultRunner) Run(ctx context.Context, p *Pipeline, opts ...Option) error {
	h, err := p.Start(ctx, mergeOptions(r.defaults, opts)...)
	if err != nil {
		return err
	}
	return h.Wait()
}

func mergeOptions(defaults, overrides []Option) []Option {
	combined := make([]Option, 0, len(defaults)+len(overrides))
	combined = append(combined, defaults...)
	combined = append(combined, overrides...)
	return combined
}
