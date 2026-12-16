package clui

import (
	"context"
	"fmt"
	"testing"
)

type noopReporter struct{}

func (noopReporter) Progress(float64, string) {}

func TestStepConversionAndExecution(t *testing.T) {
	steps := []Step{
		{
			ID: "produce-data",
			Run: func(ctx context.Context, sc *StepContext) error {
				sc.Progress(0.5, "halfway")
				sc.Set("token", "abc")
				return nil
			},
		},
		{
			ID:    "consume-data",
			Title: "Consume",
			Needs: []string{"token"},
			Run: func(ctx context.Context, sc *StepContext) error {
				value := StepMustAs[string](sc, "token")
				if value != "abc" {
					t.Fatalf("expected token to be abc, got %s", value)
				}
				return nil
			},
		},
	}

	specs, err := stepsToSpecs(steps)
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("expected 2 specs, got %d", len(specs))
	}

	if specs[0].Title != "Produce Data" {
		t.Fatalf("expected derived title, got %q", specs[0].Title)
	}
	if got := len(specs[1].Consumes); got != 1 || specs[1].Consumes[0] != ("token") {
		t.Fatalf("expected consumes token, got %+v", specs[1].Consumes)
	}

	firstResult, err := specs[0].Run(context.Background(), NewTaskInputs(nil), noopReporter{})
	if err != nil {
		t.Fatalf("first step run error: %v", err)
	}
	if firstResult[TaskKey("token")] != "abc" {
		t.Fatalf("expected output token abc, got %#v", firstResult[TaskKey("token")])
	}

	secondInputs := NewTaskInputs(firstResult)
	if _, err := specs[1].Run(context.Background(), secondInputs, noopReporter{}); err != nil {
		t.Fatalf("second step run error: %v", err)
	}
}

func TestRunStepsEmpty(t *testing.T) {
	err := RunSteps(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error for empty step slice")
	}
}

func TestStepQuestionConversion(t *testing.T) {
	q := ConfirmQuestion("confirm", "Confirm", "answer", "Continue?", true)
	specs, err := stepsToSpecs([]Step{StepQuestion(q)})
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
	if spec.ID != q.ID {
		t.Fatalf("expected spec ID %q, got %q", q.ID, spec.ID)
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
	steps := []Step{
		{
			ID: "log",
			Run: func(ctx context.Context, sc *StepContext) error {
				sc.Success("all good")
				sc.Info("processing")
				sc.InfoJSON("state", map[string]int{"count": 1})
				sc.Warn("heads up")
				sc.WarnErr("nearly", fmt.Errorf("oops"))
				sc.Error("failure imminent")
				sc.ErrorErr("fail", fmt.Errorf("boom"))
				return nil
			},
		},
	}

	if err := RunSteps(context.Background(), steps, WithTUI(false), WithConsoleWriter(writer)); err != nil {
		t.Fatalf("RunSteps error: %v", err)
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
		}, StepProvidesKeys(tokenKey, countKey)),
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
		}, StepNeedsKeys(tokenKey, countKey)),
	}

	specs, err := stepsToSpecs(steps)
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}

	if got := len(specs[0].Produces); got != 2 {
		t.Fatalf("expected typed produces, got %d", got)
	}
	if specs[0].Produces[0] != tokenKey.TaskKey() && specs[0].Produces[1] != tokenKey.TaskKey() {
		t.Fatalf("typed produce missing token key: %+v", specs[0].Produces)
	}

	result, err := specs[0].Run(context.Background(), NewTaskInputs(nil), noopReporter{})
	if err != nil {
		t.Fatalf("produce run error: %v", err)
	}
	if val, ok := result[tokenKey.TaskKey()].(string); !ok || val != "abc" {
		t.Fatalf("expected result abc, got %#v", result[tokenKey.TaskKey()])
	}
	if _, err := specs[1].Run(context.Background(), NewTaskInputs(result), noopReporter{}); err != nil {
		t.Fatalf("consume run error: %v", err)
	}
}

func TestResultBuilder(t *testing.T) {
	alphaKey := NewKey[string]("alpha")
	legacyKey := TaskKey("legacy")

	result := NewResultBuilder().
		With(alphaKey, "value").
		With(legacyKey, 42).
		Build()
	if got := result[alphaKey.TaskKey()]; got != "value" {
		t.Fatalf("expected alpha value, got %#v", got)
	}
	if got := result[legacyKey]; got != 42 {
		t.Fatalf("expected legacy value, got %#v", got)
	}

	lazy := BuildResult(func(b *ResultBuilder) {
		b.With(alphaKey, "next")
	})
	if got := lazy[alphaKey.TaskKey()]; got != "next" {
		t.Fatalf("expected build result to record value, got %#v", got)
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
		StepProvidesKeys(doneKey),
	)

	specs, err := stepsToSpecs([]Step{step})
	if err != nil {
		t.Fatalf("stepsToSpecs error: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("expected 1 spec, got %d", len(specs))
	}
	spec := specs[0]
	if spec.Group != "deploy" {
		t.Fatalf("expected group deploy, got %q", spec.Group)
	}
	if spec.MaxAttempts != 3 {
		t.Fatalf("expected max attempts 3, got %d", spec.MaxAttempts)
	}
	if !spec.ContinueOnError {
		t.Fatalf("expected continue on error to be true")
	}
}
