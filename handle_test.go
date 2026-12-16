package clui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// startConsoleHandle starts a pipeline in console mode for headless testing.
func startConsoleHandle(t *testing.T, p *Pipeline, opts ...Option) Handle {
	t.Helper()
	h, err := p.Start(context.Background(), append([]Option{WithTUI(false)}, opts...)...)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	return h
}

func TestStartWaitAndResults(t *testing.T) {
	tokenKey := NewKey[string]("demo.token")
	countKey := NewKey[int]("demo.count")

	p := NewPipeline()
	p.Step("produce", func(ctx context.Context, sc *StepContext) error {
		tokenKey.Set(sc, "abc")
		countKey.Set(sc, 7)
		sc.Progress(1, "done")
		return nil
	}, StepProvidesKeys(tokenKey, countKey))
	p.Step("consume", func(ctx context.Context, sc *StepContext) error {
		if got := tokenKey.MustFromStep(sc); got != "abc" {
			t.Errorf("expected token abc, got %q", got)
		}
		return nil
	}, StepNeedsKeys(tokenKey))

	h := startConsoleHandle(t, p)
	if err := h.Wait(); err != nil {
		t.Fatalf("Wait error: %v", err)
	}

	results := h.Results()
	if v, ok := tokenKey.From(results); !ok || v != "abc" {
		t.Fatalf("expected token abc in results, got %v (ok=%v)", v, ok)
	}
	if v, ok := countKey.From(results); !ok || v != 7 {
		t.Fatalf("expected count 7 in results, got %v (ok=%v)", v, ok)
	}

	state := h.State()
	if state.Total != 2 || state.Completed != 2 {
		t.Fatalf("expected 2/2 completed, got %+v", state)
	}

	select {
	case <-h.Done():
	default:
		t.Fatal("expected Done channel to be closed after Wait")
	}
}

func TestStartValidationFailsBeforeWork(t *testing.T) {
	p := NewPipeline()
	p.Step("build", noopStep, StepNeeds("missing.key"))

	h, err := p.Start(context.Background(), WithTUI(false))
	if err == nil {
		t.Fatal("expected validation error")
	}
	if h != nil {
		t.Fatal("expected nil handle when validation fails")
	}
}

func TestWaitReturnsStepError(t *testing.T) {
	goodKey := NewKey[string]("demo.good")

	p := NewPipeline()
	p.Step("good", func(ctx context.Context, sc *StepContext) error {
		goodKey.Set(sc, "value")
		return nil
	}, StepProvidesKeys(goodKey))
	p.Step("bad", func(ctx context.Context, sc *StepContext) error {
		return errors.New("boom")
	}, StepTitle("Bad Step"), StepContinueOnError())

	h := startConsoleHandle(t, p)
	err := h.Wait()
	if err == nil {
		t.Fatal("expected error for failed step")
	}

	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("expected *StepError in %v", err)
	}
	if stepErr.ID != "bad" {
		t.Fatalf("expected failing step id %q, got %q", "bad", stepErr.ID)
	}
	if stepErr.Title != "Bad Step" {
		t.Fatalf("expected title %q, got %q", "Bad Step", stepErr.Title)
	}
	if !strings.Contains(stepErr.Error(), `step "bad"`) || !strings.Contains(stepErr.Error(), "boom") {
		t.Fatalf("unexpected StepError message: %v", stepErr)
	}
	if !errors.Is(err, stepErr.Err) {
		t.Fatalf("expected joined error to unwrap to the step error")
	}

	// ContinueOnError kept the good step's results reachable.
	if v, ok := goodKey.From(h.Results()); !ok || v != "value" {
		t.Fatalf("expected good value in results, got %v (ok=%v)", v, ok)
	}
}

func TestHandleCancel(t *testing.T) {
	p := NewPipeline()
	p.Step("slow", func(ctx context.Context, sc *StepContext) error {
		select {
		case <-time.After(5 * time.Second):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	h := startConsoleHandle(t, p)
	go func() {
		time.Sleep(50 * time.Millisecond)
		h.Cancel()
	}()

	waited := make(chan error, 1)
	go func() { waited <- h.Wait() }()

	select {
	case <-waited:
	case <-time.After(3 * time.Second):
		t.Fatal("Wait did not return after Cancel")
	}
}

func TestStepTimeoutFailsStep(t *testing.T) {
	p := NewPipeline()
	p.Step("slow", func(ctx context.Context, sc *StepContext) error {
		select {
		case <-time.After(5 * time.Second):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, StepTimeout(30*time.Millisecond))

	h := startConsoleHandle(t, p)
	err := h.Wait()
	if err == nil {
		t.Fatal("expected timeout error")
	}
	var stepErr *StepError
	if !errors.As(err, &stepErr) {
		t.Fatalf("expected *StepError, got %v", err)
	}
	if !errors.Is(stepErr.Err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", stepErr.Err)
	}
}

func TestHandleEvents(t *testing.T) {
	p := NewPipeline()
	p.Step("alpha", noopStep)

	h := startConsoleHandle(t, p)

	var events []Event
	collected := make(chan struct{})
	go func() {
		defer close(collected)
		for ev := range h.Events() {
			events = append(events, ev)
		}
	}()

	if err := h.Wait(); err != nil {
		t.Fatalf("Wait error: %v", err)
	}
	<-collected

	if len(events) == 0 {
		t.Fatal("expected events")
	}
	if _, ok := events[0].(RunStarted); !ok {
		t.Fatalf("expected first event to be RunStarted, got %T", events[0])
	}
	if _, ok := events[len(events)-1].(RunFinished); !ok {
		t.Fatalf("expected last event to be RunFinished, got %T", events[len(events)-1])
	}

	var started, finished bool
	for _, ev := range events {
		switch e := ev.(type) {
		case TaskStarted:
			started = e.ID == "alpha" && e.Attempt == 1
		case TaskFinished:
			finished = e.ID == "alpha" && e.Err == nil && !e.Canceled
		}
	}
	if !started {
		t.Fatal("expected TaskStarted for alpha")
	}
	if !finished {
		t.Fatal("expected successful TaskFinished for alpha")
	}
}

func TestPackageLevelStart(t *testing.T) {
	greeting := NewKey[string]("demo.greeting")

	h, err := Start(context.Background(), func(p *Pipeline) {
		p.Step("hello", func(ctx context.Context, sc *StepContext) error {
			greeting.Set(sc, "hi")
			return nil
		}, StepProvidesKeys(greeting))
	}, WithTUI(false))
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	if err := h.Wait(); err != nil {
		t.Fatalf("Wait error: %v", err)
	}
	if v, ok := greeting.From(h.Results()); !ok || v != "hi" {
		t.Fatalf("expected greeting hi, got %v (ok=%v)", v, ok)
	}
}

func TestNewRunnerAppliesDefaults(t *testing.T) {
	writer := &recordingWriter{}
	runner := NewRunner(WithTUI(false), WithConsoleWriter(writer))

	steps := []Step{
		{
			ID: "log",
			Run: func(ctx context.Context, sc *StepContext) error {
				sc.Info("recorded")
				return nil
			},
		},
	}
	specs, err := stepsToSpecs(steps)
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}
	if err := runner.Run(context.Background(), specs); err != nil {
		t.Fatalf("runner error: %v", err)
	}
	if len(writer.info) == 0 || writer.info[0] != "recorded" {
		t.Fatalf("default writer option not applied: %#v", writer.info)
	}
}

func TestQuestionAliases(t *testing.T) {
	boolKey := NewKey[bool]("demo.approved")
	stringKey := NewKey[string]("demo.name")
	selectKey := NewKey[string]("demo.target")

	confirm := Confirm("confirm", "Confirm", boolKey, "Continue?", true)
	if confirm.ID != "confirm" {
		t.Fatalf("expected id confirm, got %q", confirm.ID)
	}
	if len(confirm.Produces) != 1 || confirm.Produces[0] != boolKey.TaskKey() {
		t.Fatalf("expected confirm to produce bool key, got %+v", confirm.Produces)
	}

	text := Text("name", "Name", stringKey, "Your name?", "")
	if len(text.Produces) != 1 || text.Produces[0] != stringKey.TaskKey() {
		t.Fatalf("expected text to produce string key, got %+v", text.Produces)
	}

	selectQ := SelectQuestion("target", "Target", selectKey, "Pick one", []string{"a", "b"})
	if len(selectQ.Produces) != 1 || selectQ.Produces[0] != selectKey.TaskKey() {
		t.Fatalf("expected select to produce key, got %+v", selectQ.Produces)
	}
	if selectQ.Run == nil {
		t.Fatal("expected select question to carry a Run function")
	}
}

func TestKeyFromResults(t *testing.T) {
	stringKey := NewKey[string]("k.string")
	intKey := NewKey[int]("k.int")

	results := TaskResult{
		stringKey.TaskKey(): "hello",
		intKey.TaskKey():    "not-an-int",
	}

	if v, ok := stringKey.From(results); !ok || v != "hello" {
		t.Fatalf("expected hello, got %v (ok=%v)", v, ok)
	}
	if _, ok := intKey.From(results); ok {
		t.Fatal("expected type mismatch to report false")
	}
	if _, ok := NewKey[string]("k.missing").From(results); ok {
		t.Fatal("expected missing key to report false")
	}
	if got := stringKey.MustFrom(results); got != "hello" {
		t.Fatalf("expected MustFrom hello, got %q", got)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("expected MustFrom to panic on missing key")
		}
	}()
	NewKey[string]("k.missing").MustFrom(results)
}
