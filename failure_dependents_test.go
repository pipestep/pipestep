package pipestep

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// The tests in this file cover issue #3: when a step fails terminally, tasks
// that consume its outputs can never start, and the run used to hang forever
// waiting on them. Every test guards Wait with a timeout so a regression
// fails fast instead of wedging the suite.

const waitTestTimeout = 5 * time.Second

// awaitWait calls h.Wait with a timeout guard; a hung run fails the test.
func awaitWait(t *testing.T, h Handle) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- h.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(waitTestTimeout):
		h.Cancel()
		t.Fatal("Wait did not return — the run hung")
		return nil
	}
}

// collectTaskFinished taps the event stream and returns a channel of
// TaskFinished events, closed when the run ends and everything has been
// collected. Draining it until close also synchronizes with the collector.
func collectTaskFinished(t *testing.T, h Handle) <-chan TaskFinished {
	t.Helper()
	out := make(chan TaskFinished, 16)
	go func() {
		defer close(out)
		for ev := range h.Events() {
			if tf, ok := ev.(TaskFinished); ok {
				out <- tf
			}
		}
	}()
	return out
}

// finishedByID drains the collector and indexes the events by task ID.
func finishedByID(t *testing.T, finished <-chan TaskFinished) map[string]TaskFinished {
	t.Helper()
	byID := make(map[string]TaskFinished)
	for tf := range finished {
		byID[tf.ID] = tf
	}
	return byID
}

// TestFailureCancelsDependents is the minimal reproduction from issue #3:
// step a fails, step b needs a's key. Before the fix, b never reached a
// terminal state and Wait blocked forever.
func TestFailureCancelsDependents(t *testing.T) {
	modes := map[string]ExecutionMode{"sequential": Sequential, "parallel": Parallel}
	for name, mode := range modes {
		t.Run(name, func(t *testing.T) {
			keyA := NewKey[int]("repro.a")

			p := NewPipeline()
			p.Step("a", func(_ context.Context, _ *StepContext) error {
				return errors.New("a failed")
			}, StepProvides(keyA))
			p.Step("b", func(_ context.Context, _ *StepContext) error {
				t.Error("step b must never run")
				return nil
			}, StepNeeds(keyA))

			h := startConsoleHandle(t, p, WithExecutionMode(mode))
			finished := collectTaskFinished(t, h)

			err := awaitWait(t, h)

			var stepErr *StepError
			if !errors.As(err, &stepErr) || stepErr.ID != "a" {
				t.Fatalf("expected *StepError for step %q, got %v", "a", err)
			}

			byID := finishedByID(t, finished)
			aOK, ok := byID["a"]
			if !ok {
				t.Fatal("expected a TaskFinished event for step a")
			}
			if aOK.Canceled || aOK.Err == nil {
				t.Fatalf("expected step a to finish with an error, got %+v", aOK)
			}
			bOK, ok := byID["b"]
			if !ok {
				t.Fatal("expected a TaskFinished event for canceled step b")
			}
			if !bOK.Canceled {
				t.Fatalf("expected step b to be canceled, got %+v", bOK)
			}
			if bOK.Err != nil {
				t.Fatalf("canceled dependents must not carry an error, got %v", bOK.Err)
			}

			select {
			case <-h.Done():
			default:
				t.Fatal("expected Done channel to be closed after Wait")
			}
		})
	}
}

// TestFailureCancelsDependentsTransitively verifies the transitive closure:
// b consumes a's key and c consumes b's key — when a fails, both b and c are
// canceled even though c does not directly depend on a.
func TestFailureCancelsDependentsTransitively(t *testing.T) {
	keyA := NewKey[int]("repro.transitive.a")
	keyB := NewKey[int]("repro.transitive.b")
	keyC := NewKey[int]("repro.transitive.c")

	p := NewPipeline()
	p.Step("a", func(_ context.Context, _ *StepContext) error {
		return errors.New("a failed")
	}, StepProvides(keyA))
	p.Step("b", func(_ context.Context, _ *StepContext) error {
		t.Error("step b must never run")
		return nil
	}, StepNeeds(keyA), StepProvides(keyB))
	p.Step("c", func(_ context.Context, _ *StepContext) error {
		t.Error("step c must never run")
		return nil
	}, StepNeeds(keyB), StepProvides(keyC))

	h := startConsoleHandle(t, p)
	finished := collectTaskFinished(t, h)

	err := awaitWait(t, h)

	var stepErr *StepError
	if !errors.As(err, &stepErr) || stepErr.ID != "a" {
		t.Fatalf("expected *StepError for step %q, got %v", "a", err)
	}

	byID := finishedByID(t, finished)
	for _, id := range []string{"b", "c"} {
		tf, ok := byID[id]
		if !ok {
			t.Fatalf("expected a TaskFinished event for step %s", id)
		}
		if !tf.Canceled {
			t.Fatalf("expected step %s to be canceled, got %+v", id, tf)
		}
	}
}

// TestFailureLeavesIndependentBranchesRunning makes sure only the blocked
// chain is canceled: an independent branch (d → e) must still run to
// completion, preserving parallelism.
func TestFailureLeavesIndependentBranchesRunning(t *testing.T) {
	keyA := NewKey[int]("repro.branch.a")
	keyD := NewKey[string]("repro.branch.d")

	p := NewPipeline()
	p.Step("a", func(_ context.Context, _ *StepContext) error {
		return errors.New("a failed")
	}, StepProvides(keyA))
	p.Step("b", func(_ context.Context, _ *StepContext) error {
		t.Error("step b must never run")
		return nil
	}, StepNeeds(keyA))
	p.Step("d", func(_ context.Context, sc *StepContext) error {
		keyD.Set(sc, "payload")
		return nil
	}, StepProvides(keyD))
	p.Step("e", func(_ context.Context, sc *StepContext) error {
		if got := keyD.MustFromStep(sc); got != "payload" {
			t.Errorf("expected payload, got %q", got)
		}
		return nil
	}, StepNeeds(keyD))

	h := startConsoleHandle(t, p, WithExecutionMode(Parallel))
	finished := collectTaskFinished(t, h)

	err := awaitWait(t, h)

	var stepErr *StepError
	if !errors.As(err, &stepErr) || stepErr.ID != "a" {
		t.Fatalf("expected *StepError for step %q, got %v", "a", err)
	}

	byID := finishedByID(t, finished)
	if tf := byID["b"]; !tf.Canceled {
		t.Fatalf("expected step b to be canceled, got %+v", tf)
	}
	for _, id := range []string{"d", "e"} {
		tf, ok := byID[id]
		if !ok {
			t.Fatalf("expected a TaskFinished event for step %s", id)
		}
		if tf.Canceled || tf.Err != nil {
			t.Fatalf("expected step %s to succeed, got %+v", id, tf)
		}
	}
	if v, ok := keyD.From(h.Results()); !ok || v != "payload" {
		t.Fatalf("expected independent branch results to survive, got %v (ok=%v)", v, ok)
	}
}

// TestRetrySuccessDoesNotCancelDependents guards against canceling too early:
// a step that fails one attempt but succeeds on a retry must still unblock
// its dependents.
func TestRetrySuccessDoesNotCancelDependents(t *testing.T) {
	keyA := NewKey[int]("repro.retry.a")
	var attempts atomic.Int32

	p := NewPipeline()
	p.Step("a", func(_ context.Context, sc *StepContext) error {
		if attempts.Add(1) == 1 {
			return errors.New("flaky")
		}
		keyA.Set(sc, 42)
		return nil
	}, StepProvides(keyA), StepRetries(2))
	p.Step("b", func(_ context.Context, sc *StepContext) error {
		if got := keyA.MustFromStep(sc); got != 42 {
			t.Errorf("expected 42, got %d", got)
		}
		return nil
	}, StepNeeds(keyA))

	h := startConsoleHandle(t, p)
	finished := collectTaskFinished(t, h)

	if err := awaitWait(t, h); err != nil {
		t.Fatalf("expected success after retry, got %v", err)
	}

	byID := finishedByID(t, finished)
	tf := byID["b"]
	if tf.Canceled || tf.Err != nil {
		t.Fatalf("expected step b to succeed, got %+v", tf)
	}
}

// TestContinueOnErrorWithoutKeysStillCancelsDependents pins the behavior for
// a continueOnError step that fails without producing its declared keys: its
// dependents can never satisfy consumes, so they are canceled rather than
// hanging the run.
func TestContinueOnErrorWithoutKeysStillCancelsDependents(t *testing.T) {
	keyA := NewKey[int]("repro.continue.a")

	p := NewPipeline()
	p.Step("a", func(_ context.Context, _ *StepContext) error {
		return errors.New("a failed")
	}, StepProvides(keyA), StepContinueOnError())
	p.Step("b", func(_ context.Context, _ *StepContext) error {
		t.Error("step b must never run")
		return nil
	}, StepNeeds(keyA))

	h := startConsoleHandle(t, p)
	finished := collectTaskFinished(t, h)

	err := awaitWait(t, h)
	var stepErr *StepError
	if !errors.As(err, &stepErr) || stepErr.ID != "a" {
		t.Fatalf("expected *StepError for step %q, got %v", "a", err)
	}

	byID := finishedByID(t, finished)
	if tf := byID["b"]; !tf.Canceled {
		t.Fatalf("expected step b to be canceled, got %+v", tf)
	}
}
