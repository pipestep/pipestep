package clui

import (
	"context"
	"fmt"
	"testing"
)

type noopReporter struct{}

func (noopReporter) Progress(float64, string) {}

// runSpec executes one spec directly against a fresh result store seeded
// with seed, returning whatever the step produced.
func runSpec(t *testing.T, spec taskSpec, seed TaskResult) TaskResult {
	t.Helper()
	store := newResultStore()
	if len(seed) > 0 {
		store.Set(seed)
	}
	sc := newStepContext(context.Background(), store, noopReporter{})
	if err := spec.run(context.Background(), sc); err != nil {
		t.Fatalf("step %q run error: %v", spec.id, err)
	}
	return sc.Result()
}

func TestStepConversionAndExecution(t *testing.T) {
	tokenKey := NewKey[string]("token")

	steps := []Step{
		NewStep("produce-data", func(ctx context.Context, sc *StepContext) error {
			sc.Progress(0.5, "halfway")
			tokenKey.Set(sc, "abc")
			return nil
		}),
		NewStep("consume-data", func(ctx context.Context, sc *StepContext) error {
			value := tokenKey.MustFromStep(sc)
			if value != "abc" {
				t.Fatalf("expected token to be abc, got %s", value)
			}
			return nil
		}, StepTitle("Consume"), StepNeeds(tokenKey)),
	}

	specs, err := stepsToSpecs(steps)
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("expected 2 specs, got %d", len(specs))
	}

	if specs[0].title != "Produce Data" {
		t.Fatalf("expected derived title, got %q", specs[0].title)
	}
	if got := len(specs[1].consumes); got != 1 || specs[1].consumes[0] != tokenKey.TaskKey() {
		t.Fatalf("expected consumes token, got %+v", specs[1].consumes)
	}

	firstResult := runSpec(t, specs[0], nil)
	if firstResult[tokenKey.TaskKey()] != "abc" {
		t.Fatalf("expected output token abc, got %#v", firstResult[tokenKey.TaskKey()])
	}

	runSpec(t, specs[1], firstResult)
}

func TestStepsToSpecsEmpty(t *testing.T) {
	if _, err := stepsToSpecs(nil); err == nil {
		t.Fatal("expected error for empty step slice")
	}
}

func TestStepQuestionConversion(t *testing.T) {
	answerKey := NewKey[bool]("answer")
	q := Confirm("confirm", "Confirm", answerKey, "Continue?", true)
	specs, err := stepsToSpecs([]Step{stepQuestion(q)})
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("expected 1 spec, got %d", len(specs))
	}
	spec := specs[0]
	if spec.question == nil {
		t.Fatal("expected question task")
	}
	if spec.id != q.id {
		t.Fatalf("expected spec ID %q, got %q", q.id, spec.id)
	}
}

type recordingWriter struct {
	success []string
	info    []string
	json    []string
	warn    []string
	errs    []string
}

func (r *recordingWriter) Success(message string) {
	r.success = append(r.success, message)
}

func (r *recordingWriter) Info(message string) {
	r.info = append(r.info, message)
}

func (r *recordingWriter) InfoJSON(title string, payload any) {
	r.json = append(r.json, fmt.Sprintf("%s:%v", title, payload))
}

func (r *recordingWriter) Warn(message string) {
	r.warn = append(r.warn, message)
}

func (r *recordingWriter) WarnErr(message string, err error) {
	r.warn = append(r.warn, fmt.Sprintf("%s:%v", message, err))
}

func (r *recordingWriter) Error(message string) {
	r.errs = append(r.errs, message)
}

func (r *recordingWriter) ErrorErr(message string, err error) {
	r.errs = append(r.errs, fmt.Sprintf("%s:%v", message, err))
}

func TestStepContextUsesCustomWriter(t *testing.T) {
	writer := &recordingWriter{}
	p := NewPipeline()
	p.Step("log", func(ctx context.Context, sc *StepContext) error {
		sc.Success("all good")
		sc.Info("processing")
		sc.InfoJSON("state", map[string]int{"count": 1})
		sc.Warn("heads up")
		sc.WarnErr("nearly", fmt.Errorf("oops"))
		sc.Error("failure imminent")
		sc.ErrorErr("fail", fmt.Errorf("boom"))
		return nil
	})

	h, err := p.Start(context.Background(), WithTUI(false), WithConsoleWriter(writer))
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	if err := h.Wait(); err != nil {
		t.Fatalf("Wait error: %v", err)
	}

	if len(writer.success) != 1 || writer.success[0] != "all good" {
		t.Fatalf("writer did not record success: %#v", writer.success)
	}
	if len(writer.info) == 0 || writer.info[0] != "processing" {
		t.Fatalf("writer did not record info: %#v", writer.info)
	}
	if len(writer.json) == 0 {
		t.Fatal("writer did not record json output")
	}
	if len(writer.warn) != 2 {
		t.Fatalf("expected warn entries, got %#v", writer.warn)
	}
	if len(writer.errs) < 2 {
		t.Fatalf("expected error entries, got %#v", writer.errs)
	}
}

func TestTypedKeysFlow(t *testing.T) {
	tokenKey := NewKey[string]("demo.token")
	countKey := NewKey[int]("demo.count")

	steps := []Step{
		NewStep("produce", func(ctx context.Context, sc *StepContext) error {
			tokenKey.Set(sc, "abc")
			countKey.Set(sc, 7)
			return nil
		}, StepProvides(tokenKey, countKey)),
		NewStep("consume", func(ctx context.Context, sc *StepContext) error {
			token := tokenKey.MustFromStep(sc)
			if token != "abc" {
				t.Fatalf("expected token abc, got %s", token)
			}
			count := countKey.MustFromStep(sc)
			if count != 7 {
				t.Fatalf("expected count 7, got %d", count)
			}
			return nil
		}, StepNeeds(tokenKey, countKey)),
	}

	specs, err := stepsToSpecs(steps)
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}

	if got := len(specs[0].produces); got != 2 {
		t.Fatalf("expected typed produces, got %d", got)
	}
	if specs[0].produces[0] != tokenKey.TaskKey() && specs[0].produces[1] != tokenKey.TaskKey() {
		t.Fatalf("typed produce missing token key: %+v", specs[0].produces)
	}

	result := runSpec(t, specs[0], nil)
	if val, ok := result[tokenKey.TaskKey()].(string); !ok || val != "abc" {
		t.Fatalf("expected result abc, got %#v", result[tokenKey.TaskKey()])
	}
	runSpec(t, specs[1], result)
}

func TestNewTestStepContext(t *testing.T) {
	alphaKey := NewKey[string]("alpha")
	legacyKey := TaskKey("legacy")

	sc := NewTestStepContext(TaskResult{
		alphaKey.TaskKey(): "value",
		legacyKey:          42,
	})
	if got := alphaKey.MustFromStep(sc); got != "value" {
		t.Fatalf("expected seeded alpha value, got %q", got)
	}
	if got, ok := sc.get(legacyKey); !ok || got != 42 {
		t.Fatalf("expected seeded legacy value, got %#v (ok=%v)", got, ok)
	}
	if _, ok := NewKey[string]("missing").FromStep(sc); ok {
		t.Fatal("expected missing key to report false")
	}

	alphaKey.Set(sc, "next")
	if got := sc.Result()[alphaKey.TaskKey()]; got != "next" {
		t.Fatalf("expected recorded output, got %#v", got)
	}
}

func TestStepExecutionHints(t *testing.T) {
	doneKey := NewKey[bool]("done")
	step := NewStep("retry-step", func(ctx context.Context, sc *StepContext) error {
		doneKey.Set(sc, true)
		return fmt.Errorf("boom")
	},
		StepGroup("deploy"),
		StepRetries(3),
		StepContinueOnError(),
		StepProvides(doneKey),
	)

	specs, err := stepsToSpecs([]Step{step})
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("expected 1 spec, got %d", len(specs))
	}
	spec := specs[0]
	if spec.group != "deploy" {
		t.Fatalf("expected group deploy, got %q", spec.group)
	}
	if spec.maxAttempts != 3 {
		t.Fatalf("expected max attempts 3, got %d", spec.maxAttempts)
	}
	if !spec.continueOnError {
		t.Fatalf("expected continue on error to be true")
	}
}
