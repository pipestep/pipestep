package pipestep

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The tests in this file cover the final report feature (WithReport): the
// renderer runs once after a clean (non-canceled) finish, its output prints
// to the terminal as plain text in both TUI and console modes — after the UI
// is gone, scrolling with the terminal's native scrollback — an empty result
// prints nothing, and a panicking renderer is contained.

// captureStdout redirects os.Stdout to a temp file for the duration of the
// test. The runtime's report print happens after all task-output captures
// have been restored, so the report deterministically lands in this file.
func captureStdout(t *testing.T) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "pipestep-report-*")
	if err != nil {
		t.Fatalf("create temp stdout: %v", err)
	}
	old := os.Stdout
	os.Stdout = f
	t.Cleanup(func() {
		os.Stdout = old
		_ = f.Close()
	})
	return f
}

func readStdoutFile(t *testing.T, f *os.File) string {
	t.Helper()
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatalf("read captured stdout: %v", err)
	}
	return string(data)
}

// TestPrintFinalReport pins the output contract: the renderer's block prints
// as-is with exactly one trailing newline; an empty or whitespace-only result
// (or no renderer) prints nothing.
func TestPrintFinalReport(t *testing.T) {
	var buf bytes.Buffer
	opts := Options{Report: func(results TaskResult) string { return "line1\nline2\n\n\n" }}
	printFinalReport(&buf, opts, nil)
	if got := buf.String(); got != "line1\nline2\n" {
		t.Fatalf("expected trimmed content with one trailing newline, got %q", got)
	}

	buf.Reset()
	opts.Report = func(results TaskResult) string { return "   \n\t\n " }
	printFinalReport(&buf, opts, nil)
	if buf.Len() != 0 {
		t.Fatalf("expected whitespace-only report to print nothing, got %q", buf.String())
	}

	buf.Reset()
	printFinalReport(&buf, Options{}, nil)
	if buf.Len() != 0 {
		t.Fatalf("expected no renderer to print nothing, got %q", buf.String())
	}
}

// TestPrintFinalReportPanicContained verifies a panicking renderer degrades
// to "no report" instead of taking the finished run down with it.
func TestPrintFinalReportPanicContained(t *testing.T) {
	var buf bytes.Buffer
	opts := Options{Report: func(results TaskResult) string { panic("renderer exploded") }}
	printFinalReport(&buf, opts, nil)
	if buf.Len() != 0 {
		t.Fatalf("expected a panicking renderer to print nothing, got %q", buf.String())
	}
}

// TestReportPrintedAfterCleanConsoleRun verifies the end-to-end contract in
// console mode: after a clean run the report prints to stdout as plain text,
// and the renderer receives the results the steps produced.
func TestReportPrintedAfterCleanConsoleRun(t *testing.T) {
	out := captureStdout(t)
	reported := make(chan TaskResult, 1)

	valueKey := NewKey[string]("report.value")
	p := NewPipeline()
	p.Step("gather", func(_ context.Context, sc *StepContext) error {
		valueKey.Set(sc, "payload")
		return nil
	}, StepTitle("Gather"), StepProvides(valueKey))

	h := startConsoleHandle(t, p, WithReport(func(results TaskResult) string {
		reported <- results
		return "FINAL REPORT\nvalue: payload"
	}))
	if err := awaitWait(t, h); err != nil {
		t.Fatalf("Wait error: %v", err)
	}

	select {
	case results := <-reported:
		if v, ok := valueKey.From(results); !ok || v != "payload" {
			t.Fatalf("expected the renderer to receive step results, got %v (ok=%v)", v, ok)
		}
	case <-time.After(waitTestTimeout):
		t.Fatal("report renderer was never called")
	}

	got := readStdoutFile(t, out)
	if !strings.Contains(got, "FINAL REPORT") || !strings.Contains(got, "value: payload") {
		t.Fatalf("expected the report on stdout, got:\n%s", got)
	}
}

// TestReportNotRenderedOnCancel pins the gating: a canceled run never renders
// the report.
func TestReportNotRenderedOnCancel(t *testing.T) {
	out := captureStdout(t)
	called := make(chan struct{}, 1)

	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	p := NewPipeline()
	p.Step("blocker", func(_ context.Context, _ *StepContext) error {
		<-release
		return nil
	})

	h := startConsoleHandle(t, p, WithReport(func(results TaskResult) string {
		select {
		case called <- struct{}{}:
		default:
		}
		return "SHOULD NEVER PRINT"
	}))

	// Wait until the step is actually running before canceling.
	deadline := time.After(waitTestTimeout)
	started := false
	for !started {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				t.Fatal("event stream closed before the step started")
			}
			if _, ok := ev.(TaskStarted); ok {
				started = true
			}
		case <-deadline:
			t.Fatal("step never started")
		}
	}

	h.Cancel()
	if err := awaitWait(t, h); err != nil {
		t.Fatalf("Wait error: %v", err)
	}
	unblock()

	select {
	case <-called:
		t.Fatal("a canceled run must not render the report")
	case <-time.After(200 * time.Millisecond):
		// renderer did not run — right
	}
	if got := readStdoutFile(t, out); strings.Contains(got, "SHOULD NEVER PRINT") {
		t.Fatalf("a canceled run must not print the report, got:\n%s", got)
	}
}

// TestReportPrintedDespiteStepFailure pins the semantics: a run that finishes
// cleanly with a failed step still renders the report (the run was not
// canceled), while Wait still reports the step error.
func TestReportPrintedDespiteStepFailure(t *testing.T) {
	out := captureStdout(t)
	reported := make(chan struct{}, 1)

	p := NewPipeline()
	p.Step("bad", func(_ context.Context, _ *StepContext) error {
		return errors.New("boom")
	})

	h := startConsoleHandle(t, p, WithReport(func(results TaskResult) string {
		reported <- struct{}{}
		return "FINAL REPORT DESPITE FAILURE"
	}))
	if err := awaitWait(t, h); err == nil {
		t.Fatal("expected the step error from Wait")
	}

	select {
	case <-reported:
	case <-time.After(waitTestTimeout):
		t.Fatal("report renderer was never called")
	}
	if got := readStdoutFile(t, out); !strings.Contains(got, "FINAL REPORT DESPITE FAILURE") {
		t.Fatalf("expected the report on stdout despite the step failure, got:\n%s", got)
	}
}

// TestFullRuntimePrintsReportThenExits drives the whole TUI runtime
// headlessly: the run finishes, the UI exits on its own (the report no longer
// overrides auto-exit — there is nothing to read in the UI anymore), the
// renderer receives the produced results, and the report prints to the
// terminal once the UI is gone.
func TestFullRuntimePrintsReportThenExits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inputR, inputW := io.Pipe()
	t.Cleanup(func() { inputW.Close() })

	out := captureStdout(t)
	reported := make(chan TaskResult, 1)

	resultKey := NewKey[string]("demo.value")
	specs, err := stepsToSpecs([]Step{
		NewStep("gather", func(_ context.Context, sc *StepContext) error {
			resultKey.Set(sc, "payload")
			return nil
		}, StepTitle("Gather"), StepProvides(resultKey)),
	})
	if err != nil {
		t.Fatalf("stepsToSpecs: %v", err)
	}

	opts := applyOptions([]Option{
		WithAutoExit(true),
		WithReport(func(results TaskResult) string {
			reported <- results
			return "FINAL REPORT\nvalue: payload"
		}),
	})

	h, err := startTUIRuntimeWithProgram(ctx, specs, opts, func(m tea.Model, programOpts ...tea.ProgramOption) *tea.Program {
		return tea.NewProgram(m, append(programOpts,
			tea.WithInput(inputR),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		)...)
	})
	if err != nil {
		t.Fatalf("startTUIRuntime: %v", err)
	}

	// No key is ever sent: with auto-exit on, the program must come down on
	// its own now that the report no longer holds the UI open.
	if err := awaitWait(t, h); err != nil {
		t.Fatalf("Wait error: %v", err)
	}

	select {
	case results := <-reported:
		if v, ok := resultKey.From(results); !ok || v != "payload" {
			t.Fatalf("expected the renderer to receive step results, got %v (ok=%v)", v, ok)
		}
	case <-time.After(waitTestTimeout):
		t.Fatal("report renderer was never called")
	}

	if got := readStdoutFile(t, out); !strings.Contains(got, "FINAL REPORT") || !strings.Contains(got, "value: payload") {
		t.Fatalf("expected the report on stdout after the run, got:\n%s", got)
	}
}

// TestReportNotRenderedOnCancelTUI covers the TUI runtime's gating: canceling
// a running pipeline exits the program without rendering the report.
func TestReportNotRenderedOnCancelTUI(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inputR, inputW := io.Pipe()
	t.Cleanup(func() { inputW.Close() })

	out := captureStdout(t)
	called := make(chan struct{}, 1)

	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)

	specs, err := stepsToSpecs([]Step{
		NewStep("blocker", func(_ context.Context, _ *StepContext) error {
			<-release
			return nil
		}, StepTitle("Blocker")),
	})
	if err != nil {
		t.Fatalf("stepsToSpecs: %v", err)
	}

	opts := applyOptions([]Option{
		WithAutoExit(true),
		WithReport(func(results TaskResult) string {
			select {
			case called <- struct{}{}:
			default:
			}
			return "SHOULD NEVER PRINT"
		}),
	})

	h, err := startTUIRuntimeWithProgram(ctx, specs, opts, func(m tea.Model, programOpts ...tea.ProgramOption) *tea.Program {
		return tea.NewProgram(m, append(programOpts,
			tea.WithInput(inputR),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		)...)
	})
	if err != nil {
		t.Fatalf("startTUIRuntime: %v", err)
	}

	deadline := time.After(waitTestTimeout)
	started := false
	for !started {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				t.Fatal("event stream closed before the step started")
			}
			if _, ok := ev.(TaskStarted); ok {
				started = true
			}
		case <-deadline:
			t.Fatal("step never started")
		}
	}

	h.Cancel()
	if err := awaitWait(t, h); err != nil {
		t.Fatalf("Wait error: %v", err)
	}
	unblock()

	select {
	case <-called:
		t.Fatal("a canceled run must not render the report")
	case <-time.After(200 * time.Millisecond):
		// renderer did not run — right
	}
	if got := readStdoutFile(t, out); strings.Contains(got, "SHOULD NEVER PRINT") {
		t.Fatalf("a canceled run must not print the report, got:\n%s", got)
	}
}
