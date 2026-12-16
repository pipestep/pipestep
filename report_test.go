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

// TestReportPageKeys verifies page-level navigation (space / PgDn / PgUp)
// moves the report viewport a page at a time while the report is on screen.
func TestReportPageKeys(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return longReport(120)
	}, 1)
	m.Update(executorFinishedMsg{})
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}

	m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeySpace}))
	off := m.reportViewport.YOffset()
	if off == 0 {
		t.Fatal("expected space to page down the report")
	}

	m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyPgDown}))
	off2 := m.reportViewport.YOffset()
	if off2 <= off {
		t.Fatalf("expected PgDn to page further down, offset %d (was %d)", off2, off)
	}

	m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyPgUp}))
	if off3 := m.reportViewport.YOffset(); off3 >= off2 {
		t.Fatalf("expected PgUp to page back up, offset %d (was %d)", off3, off2)
	}

	// Page keys must not move the task selection.
	if m.selected != 0 {
		t.Fatalf("report page keys must not move the task selection, selected=%d", m.selected)
	}
}

// TestReportRendersFullBleed pins the report's full-bleed rendering: the
// viewport spans the whole window width with no pane chrome (border or
// padding) around it, so the report reads as plain full-width output instead
// of a bordered log dump.
func TestReportRendersFullBleed(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return "FINAL REPORT\n" + longReport(60)
	}, 2)
	m.Update(taskStartedMsg{ID: "task-0", At: time.Now()})
	m.Update(executorFinishedMsg{})
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}

	if w := m.reportViewport.Width(); w != 100 {
		t.Fatalf("expected the report viewport to span the full window width, got %d (window is 100)", w)
	}

	view := m.View().Content
	for _, chrome := range []string{"╭", "╮", "╰", "╯", "│"} {
		if strings.Contains(view, chrome) {
			t.Fatalf("the report must render without pane chrome, found %q in:\n%s", chrome, view)
		}
	}
	if !strings.Contains(view, "FINAL REPORT") {
		t.Fatalf("expected the report content on screen, got:\n%s", view)
	}
}

// TestReportViewportHeightFitsContent pins the height contract: the report
// viewport is only as tall as the rendered text needs — capped at the body
// area for long reports — never padded to the full frame.
func TestReportViewportHeightFitsContent(t *testing.T) {
	// Short report: the viewport is exactly as tall as the text.
	m := newReportModel(t, func(results TaskResult) string {
		return "line one\nline two\nline three"
	}, 1)
	m.Update(executorFinishedMsg{})
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}
	if h := m.reportViewport.Height(); h != 3 {
		t.Fatalf("expected a 3-line report to size the viewport to 3 rows, got %d", h)
	}
	if body := m.bodyHeight(); body <= 3 {
		t.Fatalf("test sanity: body height %d should exceed the report height", body)
	}

	// Long report: capped at the body area, which is what makes it scrollable.
	long := newReportModel(t, func(results TaskResult) string {
		return longReport(200)
	}, 1)
	long.Update(executorFinishedMsg{})
	if h := long.reportViewport.Height(); h != long.bodyHeight() {
		t.Fatalf("expected a long report to be capped at the body height %d, got %d", long.bodyHeight(), h)
	}

	// Wrapped lines count: a line wider than the window wraps and adds rows.
	wide := newReportModel(t, func(results TaskResult) string {
		return strings.Repeat("x", 250) // width 100 → 3 wrapped rows
	}, 1)
	wide.Update(executorFinishedMsg{})
	if h := wide.reportViewport.Height(); h != 3 {
		t.Fatalf("expected a 250-column line to wrap to 3 rows at width 100, got %d", h)
	}
}

// TestReportBackKeyReturnsToTaskView verifies the back key (b / h / left)
// deactivates the report and restores the task view with the run's final
// state, while the exit keys keep exiting.
func TestReportBackKeyReturnsToTaskView(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return "FINAL REPORT"
	}, 2)
	m.Update(taskStartedMsg{ID: "task-0", At: time.Now()})
	m.Update(taskFinishedMsg{ID: "task-0", At: time.Now()})
	m.Update(executorFinishedMsg{})
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}

	m.Update(tea.KeyPressMsg(tea.Key{Text: "b"}))
	if m.reportActive {
		t.Fatal("expected b to deactivate the report")
	}
	if !m.waitingForExit {
		t.Fatal("expected the UI to still wait for the exit key after going back")
	}

	view := m.View().Content
	if !strings.Contains(view, "Task 0") || !strings.Contains(view, "Task 1") {
		t.Fatalf("expected the task view to be back, got:\n%s", view)
	}
	if strings.Contains(view, "FINAL REPORT") {
		t.Fatalf("expected the report to be gone after going back, got:\n%s", view)
	}

	// Enter must still quit from the task view once the run is finished.
	_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if cmd == nil {
		t.Fatal("expected a command from Enter after going back")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected Enter to quit after going back, got %T", cmd())
	}

	// h / left are equivalent back keys.
	m2 := newReportModel(t, func(results TaskResult) string { return "R" }, 1)
	m2.Update(executorFinishedMsg{})
	m2.Update(tea.KeyPressMsg(tea.Key{Text: "h"}))
	if m2.reportActive {
		t.Fatal("expected h to deactivate the report")
	}
	m2.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyLeft}))
	// Pressing the back key again in the task view must be a no-op, not quit.
	m3 := newReportModel(t, func(results TaskResult) string { return "R" }, 1)
	m3.Update(tea.KeyPressMsg(tea.Key{Text: "b"}))
	if m3.reportActive {
		t.Fatal("b must not activate the report")
	}
}

// TestReportReopenAfterBack verifies the round trip: b leaves the report,
// the exit prompt points at r while it is hidden, and r brings the report
// back at the same scroll position.
func TestReportReopenAfterBack(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return longReport(60)
	}, 2)
	m.Update(executorFinishedMsg{})
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}

	// Scroll partway down so the test can verify the position survives.
	m.Update(tea.KeyPressMsg(tea.Key{Text: "j"}))
	m.Update(tea.KeyPressMsg(tea.Key{Text: "j"}))
	offset := m.reportViewport.YOffset()
	if offset != 2 {
		t.Fatalf("expected offset 2 after two line scrolls, got %d", offset)
	}

	m.Update(tea.KeyPressMsg(tea.Key{Text: "b"}))
	if m.reportActive {
		t.Fatal("expected b to deactivate the report")
	}
	back := m.View().Content
	if !strings.Contains(back, "r to reopen the report") {
		t.Fatalf("expected the exit prompt to point at r, got:\n%s", back)
	}

	m.Update(tea.KeyPressMsg(tea.Key{Text: "r"}))
	if !m.reportActive {
		t.Fatal("expected r to reopen the report")
	}
	if off := m.reportViewport.YOffset(); off != offset {
		t.Fatalf("expected the scroll position to survive the round trip, offset %d (was %d)", off, offset)
	}
	reopened := m.View().Content
	if !strings.Contains(reopened, "report line 002") {
		t.Fatalf("expected the report content back on screen, got:\n%s", reopened)
	}
	if strings.Contains(reopened, "r to reopen") {
		t.Fatal("the reopen hint must only show while the report is hidden")
	}

	// r while the report is already on screen is a no-op, not a reset.
	m.Update(tea.KeyPressMsg(tea.Key{Text: "r"}))
	if !m.reportActive {
		t.Fatal("expected the report to stay on screen")
	}
	if off := m.reportViewport.YOffset(); off != offset {
		t.Fatalf("expected r on the report to be a no-op, offset %d (was %d)", off, offset)
	}
}

// TestReopenKeyNoopWithoutReport pins that r only works when a non-empty
// report was actually rendered: no renderer, or an empty one, keeps the
// task view untouched.
func TestReopenKeyNoopWithoutReport(t *testing.T) {
	cases := []struct {
		name   string
		render ReportRenderer
	}{
		{"no renderer", nil},
		{"empty renderer", func(results TaskResult) string { return "   \n " }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newReportModel(t, tc.render, 1)
			m.Update(executorFinishedMsg{})
			m.Update(tea.KeyPressMsg(tea.Key{Text: "r"}))
			if m.reportActive {
				t.Fatal("r must not activate a report that was never rendered")
			}
			if !strings.Contains(m.View().Content, "Task 0") {
				t.Fatal("expected the task view to stay on screen")
			}
		})
	}
}

// TestReportFooterOmitsProgressBar pins item 2 of issue #7: the finished
// report shows a slim footer (navigation hints) instead of the task view's
// progress bar and run counts.
func TestReportFooterOmitsProgressBar(t *testing.T) {
	m := newReportModel(t, func(results TaskResult) string {
		return "FINAL REPORT"
	}, 3)
	m.Update(taskStartedMsg{ID: "task-0", At: time.Now()})
	m.Update(executorFinishedMsg{})
	if !m.reportActive {
		t.Fatal("expected the report to take over the frame")
	}

	view := m.View().Content
	if strings.Contains(view, "▰") || strings.Contains(view, "▱") {
		t.Fatalf("report footer must not render the progress bar, got:\n%s", view)
	}
	if strings.Contains(view, "3/3") {
		t.Fatalf("report footer must not render run counts, got:\n%s", view)
	}
	for _, want := range []string{"b back", "PgUp"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected report footer to contain %q, got:\n%s", want, view)
		}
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
