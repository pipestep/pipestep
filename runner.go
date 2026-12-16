package clui

import (
	"context"
	"sync"
)

// Runner abstracts the execution of task specs so callers can replace the UI in tests.
type Runner interface {
	Run(ctx context.Context, specs []TaskSpec, opts ...Option) error
}

type runnerFunc func(ctx context.Context, specs []TaskSpec, opts ...Option) error

func (fn runnerFunc) Run(ctx context.Context, specs []TaskSpec, opts ...Option) error {
	return fn(ctx, specs, opts...)
}

var runnerMu = struct {
	sync.RWMutex
	current Runner
}{}

func init() {
	runnerMu.Lock()
	runnerMu.current = runnerFunc(RunTasksUI)
	runnerMu.Unlock()
}

// NewRunner returns a Runner that applies the given default options before
// any caller-provided options. Unlike SetRunner, this is a value you own:
// safe to inject into dependency containers (samber/do, wire, ...) and to
// share across concurrent tests without global state.
//
//	runner := clui.NewRunner(clui.WithTitle("PF Pipeline"))
//	do.ProvideValue[clui.Runner](container, runner)
func NewRunner(defaults ...Option) Runner {
	return runnerFunc(func(ctx context.Context, specs []TaskSpec, opts ...Option) error {
		combined := make([]Option, 0, len(defaults)+len(opts))
		combined = append(combined, defaults...)
		combined = append(combined, opts...)
		return RunTasksUI(ctx, specs, combined...)
	})
}

// SetRunner swaps the global runner used by AttachToCommand. Returns a restore func.
func SetRunner(r Runner) func() {
	if r == nil {
		panic("clui: runner cannot be nil")
	}
	runnerMu.Lock()
	prev := runnerMu.current
	runnerMu.current = r
	runnerMu.Unlock()
	return func() {
		runnerMu.Lock()
		runnerMu.current = prev
		runnerMu.Unlock()
	}
}

func currentRunner() Runner {
	runnerMu.RLock()
	defer runnerMu.RUnlock()
	return runnerMu.current
}
