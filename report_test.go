package pipestep

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The tests in this file cover the final report feature (WithReport, issue
// #4): when the run finishes normally, the renderer's output takes over the
// TUI frame, auto-exit is overridden so the report can be read, and the
// existing scroll/exit keys keep working.

func newReportModel(t *testing.T, render ReportRenderer, taskCount int) *model {
	t.Helper()
	opts := defaultOptions()
	opts.Report = render
	specs := make([]taskSpec, taskCount)
	for i := range specs {
		specs[i] = taskSpec{id: fmt.Sprintf("task-%d", i), title: fmt.Sprintf("Task %d", i)}
	}
	m := newModel(specs, opts, make(chan tea.Msg, 16), nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func longReport(lineCount int) string {
	lines := make([]string, lineCount)
	for i := range lines {
		lines[i] = fmt.Sprintf("report line %03d", i)
	}
	return strings.Join(lines, "\n")
}

// TestReportTakesOverFrameOnFinish verifies the completion contract: with a
// report registered, executorFinishedMsg shows the report instead of quitting,
// keeps the UI open for the exit key, and replaces the task list/log pane.
func TestReportTakesOverFrameOnFinish(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return "FINAL REPORT\nvalue: hello"
	}, 1)

	_, cmd := m.Update(executorFinishedMsg{})
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Fatal("report must keep the UI open; auto-exit must not fire")
		}
	}
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}
	if !m.waitingForExit {
		t.Fatal("expected the UI to wait for the exit key")
	}

	view := m.View().Content
	for _, want := range []string{"FINAL REPORT", "value: hello", "press Enter"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected report view to contain %q, got:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Task 0") {
		t.Fatalf("expected the task list to be replaced by the report, got:\n%s", view)
	}

	// The exit prompt must still work: Enter quits.
	_, cmd = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if cmd == nil {
		t.Fatal("expected a command from Enter after the report")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected Enter to quit after the report, got %T", cmd())
	}
}

// TestReportScrollKeys verifies the navigation keys drive the report viewport
// while the report is on screen, without moving the task selection.
func TestReportScrollKeys(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return longReport(60)
	}, 2)
	m.Update(taskStartedMsg{ID: "task-0", At: time.Now()})
	m.Update(executorFinishedMsg{})
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}

	if off := m.reportViewport.YOffset(); off != 0 {
		t.Fatalf("expected the report to start at the top, offset %d", off)
	}

	m.Update(tea.KeyPressMsg(tea.Key{Text: "j"}))
	if off := m.reportViewport.YOffset(); off != 1 {
		t.Fatalf("expected one-line scroll down, offset %d", off)
	}

	m.Update(tea.KeyPressMsg(tea.Key{Text: "G"}))
	if off := m.reportViewport.YOffset(); off <= 1 {
		t.Fatalf("expected G to jump to the bottom, offset %d", off)
	}

	m.Update(tea.KeyPressMsg(tea.Key{Text: "g"}))
	if off := m.reportViewport.YOffset(); off != 0 {
		t.Fatalf("expected g to jump to the top, offset %d", off)
	}

	// Scrolling up at the top must stay clamped, and task selection must
	// never move while the report is on screen.
	m.Update(tea.KeyPressMsg(tea.Key{Text: "k"}))
	if off := m.reportViewport.YOffset(); off != 0 {
		t.Fatalf("expected scrolling up at the top to clamp, offset %d", off)
	}
	if m.selected != 0 {
		t.Fatalf("report keys must not move the task selection, selected=%d", m.selected)
	}
}

// TestEmptyReportKeepsAutoExit pins the opt-out: a renderer that returns
// nothing leaves the normal completion flow (auto-exit) untouched.
func TestEmptyReportKeepsAutoExit(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return "   \n\t\n "
	}, 1)

	_, cmd := m.Update(executorFinishedMsg{})
	if m.reportActive {
		t.Fatal("an empty report must not take over the frame")
	}
	if m.waitingForExit {
		t.Fatal("expected auto-exit to stay in control")
	}
	if cmd == nil {
		t.Fatal("expected a quit command from auto-exit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected auto-exit to quit, got %T", cmd())
	}
}

// TestReportRendererPanicIsContained verifies a panicking renderer degrades
// to the normal completion flow instead of taking the UI down.
func TestReportRendererPanicIsContained(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		panic("renderer exploded")
	}, 1)

	_, cmd := m.Update(executorFinishedMsg{})
	if m.reportActive {
		t.Fatal("a panicking renderer must not take over the frame")
	}
	if cmd == nil {
		t.Fatal("expected a quit command from auto-exit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected auto-exit to quit, got %T", cmd())
	}
}

// TestReportIgnoredInConsoleMode pins the scope: the renderer never runs in
// console mode (WithTUI(false)).
func TestReportIgnoredInConsoleMode(t *testing.T) {
	rendered := false
	p := NewPipeline()
	p.Step("alpha", func(_ context.Context, _ *StepContext) error { return nil })

	h := startConsoleHandle(t, p, WithReport(func(results TaskResult) string {
		rendered = true
		return "should never render"
	}))
	if err := h.Wait(); err != nil {
		t.Fatalf("Wait error: %v", err)
	}
	if rendered {
		t.Fatal("report renderer must not run in console mode")
	}
}

// TestFullRuntimeShowsReportThenExits drives the whole TUI runtime headlessly:
// the run finishes, the report takes over the frame (holding the UI open even
// with auto-exit on), the renderer receives the produced results, and Enter
// brings the program down so Wait returns.
func TestFullRuntimeShowsReportThenExits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inputR, inputW := io.Pipe()
	t.Cleanup(func() { inputW.Close() })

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

	reported := make(chan TaskResult, 1)
	opts := applyOptions([]Option{
		WithAutoExit(true),
		WithReport(func(results TaskResult) string {
			reported <- results
			return "FINAL REPORT\nvalue: payload"
		}),
	})

	var modelRef *model
	h, err := startTUIRuntimeWithProgram(ctx, specs, opts, func(m tea.Model, programOpts ...tea.ProgramOption) *tea.Program {
		if mm, ok := m.(*model); ok {
			modelRef = mm
		}
		return tea.NewProgram(m, append(programOpts,
			tea.WithInput(inputR),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
		)...)
	})
	if err != nil {
		t.Fatalf("startTUIRuntime: %v", err)
	}

	waitDone := make(chan error, 1)
	go func() { waitDone <- h.Wait() }()

	// Wait for the run to finish.
	finished := false
	deadline := time.After(5 * time.Second)
	for !finished {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				t.Fatal("event stream closed before RunFinished")
			}
			if _, ok := ev.(RunFinished); ok {
				finished = true
			}
		case <-deadline:
			t.Fatal("run did not finish in time")
		}
	}

	// Give the bridge a moment, then assert the report held the UI open:
	// with auto-exit on, the program would already be down without it.
	time.Sleep(150 * time.Millisecond)
	select {
	case err := <-waitDone:
		t.Fatalf("program exited without showing the report: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	if _, err := inputW.Write([]byte("\r")); err != nil {
		t.Fatalf("write enter: %v", err)
	}

	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("Wait returned error: %v", err)
		}
	case <-time.After(exitTestTimeout):
		t.Fatal("program did not exit after Enter")
	}

	// The program has exited, so the model is no longer mutating: it is
	// safe to inspect.
	if modelRef == nil {
		t.Fatal("model was not captured")
	}
	if !modelRef.reportActive {
		t.Fatal("expected the report to have taken over the frame")
	}

	select {
	case results := <-reported:
		if v, ok := resultKey.From(results); !ok || v != "payload" {
			t.Fatalf("expected the renderer to receive step results, got %v (ok=%v)", v, ok)
		}
	case <-time.After(exitTestTimeout):
		t.Fatal("report renderer was never called")
	}
}
