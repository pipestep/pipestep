package pipestep

import (
	"context"
	"io"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The exit behavior spans three layers: the terminal input decoder
// (ultraviolet), the model's key handling, and Bubble Tea's command
// dispatch. These tests drive a real tea.Program with piped input to verify
// the whole chain — raw key bytes in, clean program exit out. The bytes used
// here are exactly what the Windows VT-input reader emits for each key
// (ultraviolet's terminal_windows.go puts the console in
// ENABLE_VIRTUAL_TERMINAL_INPUT mode, so keys arrive as plain bytes).

const exitTestTimeout = 3 * time.Second

// startExitTestProgram starts a real Bubble Tea program running the pipestep
// model with piped input, then marks the run finished. The returned writer
// feeds raw key bytes into the program; the returned channel receives the
// error from program.Run.
func startExitTestProgram(t *testing.T, autoExit bool) (*io.PipeWriter, <-chan error) {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	inputR, inputW := io.Pipe()
	t.Cleanup(func() { inputW.Close() })

	opts := defaultOptions()
	opts.AutoExit = autoExit
	m := newModel([]taskSpec{{id: "alpha", title: "Alpha"}}, opts, make(chan tea.Msg, 64), nil)

	p := tea.NewProgram(m,
		tea.WithInput(inputR),
		tea.WithOutput(io.Discard),
		tea.WithContext(ctx),
		tea.WithoutRenderer(),
	)

	runDone := make(chan error, 1)
	go func() {
		_, err := p.Run()
		runDone <- err
	}()

	// Send blocks until the program is running, so do it out-of-band. The
	// executor-finished message is queued before any key written below, so
	// ordering is preserved.
	go func() { p.Send(executorFinishedMsg{}) }()
	time.Sleep(150 * time.Millisecond)

	return inputW, runDone
}

func awaitCleanExit(t *testing.T, runDone <-chan error, what string) {
	t.Helper()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("%s: program exited with error: %v", what, err)
		}
	case <-time.After(exitTestTimeout):
		t.Fatalf("%s: program did not exit — the key never reached the quit path", what)
	}
}

// TestExitKeysAfterRunFinished feeds the raw bytes each exit key produces on
// a VT terminal and asserts the program quits cleanly with AutoExit off.
func TestExitKeysAfterRunFinished(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{"enter (CR)", "\r"},
		{"enter (LF, decodes to ctrl+j)", "\n"},
		{"ctrl+c", "\x03"},
		{"q", "q"},
		{"esc", "\x1b"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inputW, runDone := startExitTestProgram(t, false)
			if _, err := inputW.Write([]byte(tc.key)); err != nil {
				t.Fatalf("write %s: %v", tc.name, err)
			}
			awaitCleanExit(t, runDone, tc.name)
		})
	}
}

// TestAutoExitQuitsWithoutKeys verifies the other side of the contract: with
// AutoExit on, the run-finished message alone terminates the program.
func TestAutoExitQuitsWithoutKeys(t *testing.T) {
	_, runDone := startExitTestProgram(t, true)
	awaitCleanExit(t, runDone, "auto-exit")
}

// TestFullRuntimeExitsOnEnterAfterRun drives the entire TUI runtime — real
// controller, event bus, bridge, unbuffered update channel, model, and
// Bubble Tea program — over piped I/O. It is the closest headless
// reproduction of the reported flow: the run finishes, the footer invites an
// exit key, and Enter must bring the program down. Wait only returns after
// program.Run has returned, so its return proves the exit.
func TestFullRuntimeExitsOnEnterAfterRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inputR, inputW := io.Pipe()
	t.Cleanup(func() { inputW.Close() })

	specs, err := stepsToSpecs([]Step{
		NewStep("alpha", func(context.Context, *StepContext) error { return nil }, StepTitle("Alpha")),
		NewStep("beta", func(context.Context, *StepContext) error { return nil }, StepTitle("Beta")),
	})
	if err != nil {
		t.Fatalf("stepsToSpecs: %v", err)
	}

	opts := applyOptions([]Option{WithAutoExit(false)})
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

	waitDone := make(chan error, 1)
	go func() { waitDone <- h.Wait() }()

	// Wait for the run to finish (events are buffered, so no reader needed yet).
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

	// Give the bridge a moment to deliver the finished message to the model,
	// then press Enter.
	time.Sleep(150 * time.Millisecond)
	if _, err := inputW.Write([]byte("\r")); err != nil {
		t.Fatalf("write enter: %v", err)
	}

	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("Wait returned error: %v", err)
		}
	case <-time.After(exitTestTimeout):
		t.Fatal("program did not exit after Enter — Wait is still blocked on program.Run")
	}
}

// TestHandleKeyAfterRunFinished pins the model-level contract without I/O:
// with AutoExit off and the run finished, every exit key must produce a
// command that yields a QuitMsg.
func TestHandleKeyAfterRunFinished(t *testing.T) {
	opts := defaultOptions()
	opts.AutoExit = false
	m := newModel([]taskSpec{{id: "alpha", title: "Alpha"}}, opts, make(chan tea.Msg, 64), nil)

	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(taskStartedMsg{ID: "alpha", At: time.Now()})
	m.Update(taskFinishedMsg{ID: "alpha", At: time.Now()})
	m.Update(executorFinishedMsg{})
	if !m.waitingForExit {
		t.Fatal("expected waitingForExit after executorFinishedMsg with AutoExit off")
	}

	keys := []tea.KeyMsg{
		tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}),
		tea.KeyPressMsg(tea.Key{Code: 'c', Mod: tea.ModCtrl}),
		tea.KeyPressMsg(tea.Key{Text: "q"}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}),
	}
	for _, key := range keys {
		_, cmd := m.Update(key)
		if cmd == nil {
			t.Fatalf("key %q after run finished: expected a quit command, got nil", key.String())
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("key %q after run finished: expected QuitMsg, got %T", key.String(), cmd())
		}
	}

	// Key releases must never trigger actions: v2 delivers a release
	// alongside every press.
	if _, cmd := m.Update(tea.KeyReleaseMsg(tea.Key{Code: tea.KeyEnter})); cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Fatal("Enter release after run finished must not quit")
		}
	}

	// Mid-run, Enter must NOT quit — it only pins selection. Update always
	// returns a batch (listen+tick); calling it just packages the sub-commands.
	m2 := newModel([]taskSpec{{id: "alpha", title: "Alpha"}}, defaultOptions(), make(chan tea.Msg, 64), nil)
	m2.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	_, cmd := m2.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if cmd == nil {
		t.Fatal("expected batched listen/tick commands mid-run")
	}
	if _, ok := cmd().(tea.QuitMsg); ok {
		t.Fatal("Enter mid-run must not produce a quit command")
	}

	// A 'j' release mid-run must not move the selection.
	m2.Update(tea.KeyReleaseMsg(tea.Key{Text: "j"}))
	if m2.selected != 0 {
		t.Fatalf("key release must not navigate: selected=%d", m2.selected)
	}
}
