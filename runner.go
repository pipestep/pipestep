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
