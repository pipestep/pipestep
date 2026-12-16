package pipestep

import (
	"context"
	"errors"
	"io"
	"regexp"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

var ansiSGR = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

func stripSGR(s string) string { return ansiSGR.ReplaceAllString(s, "") }

// TestPublishJSONLogOrder reproduces the field report where a JSON block's
// closing bracket appeared near the top of the log pane while the block's
// end was missing it. It drives the real runtime — controller, output
// capture, event bus, bridge, and model — headlessly, in the same sequential
// mode as the pipeline example, and asserts every captured line arrives in
// the exact order it was written. Repeated to shake out ordering races.
func TestPublishJSONLogOrder(t *testing.T) {
	rawKey := NewKey[string]("data.raw")

	want := []string{
		"ready to publish payload-655-processed to staging",
		"published successfully",
		"release note: asdads",
		"Publish Summary:",
		"{",
		`  "notes": "asdsad",`,
		`  "processed": "payload-655-processed",`,
		`  "target": "staging"`,
		"}",
	}

	for iter := range 25 {
		ctx, cancel := context.WithCancel(context.Background())
		inputR, inputW := io.Pipe()
		t.Cleanup(func() { inputW.Close() })

		specs, err := stepsToSpecs([]Step{
			NewStep("fetch", func(ctx context.Context, sc *StepContext) error {
				sc.Info("request 1/5")
				rawKey.Set(sc, "payload-655")
				sc.InfoJSON("Payload", map[string]any{"value": "payload-655"})
				sc.WarnErr("rate limit budget", errors.New("demo warning"))
				return nil
			}, StepTitle("Fetch Data"), StepProvides(rawKey)),
			NewStep("publish", func(ctx context.Context, sc *StepContext) error {
				_ = rawKey.MustFromStep(sc)
				sc.Info("ready to publish payload-655-processed to staging")
				time.Sleep(20 * time.Millisecond)
				sc.Success("published successfully")
				sc.Info("release note: asdads")
				sc.InfoJSON("Publish Summary", map[string]any{
					"target":    "staging",
					"processed": "payload-655-processed",
					"notes":     "asdsad",
				})
				return nil
			}, StepTitle("Publish"), StepNeeds(rawKey)),
		})
		if err != nil {
			t.Fatalf("stepsToSpecs: %v", err)
		}

		var modelRef *model
		opts := applyOptions([]Option{
			WithExecutionMode(Sequential),
			WithAutoExit(true),
			WithMaxHeight(24),
		})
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
			t.Fatalf("iter %d: startTUIRuntime: %v", iter, err)
		}

		var busLogs []string
		finished := false
		deadline := time.After(10 * time.Second)
		for !finished {
			select {
			case ev, ok := <-h.Events():
				if !ok {
					t.Fatalf("iter %d: event stream closed before RunFinished", iter)
				}
				switch e := ev.(type) {
				case TaskLog:
					if e.ID == "publish" {
						busLogs = append(busLogs, stripSGR(e.Line))
					}
				case RunFinished:
					finished = true
				}
			case <-deadline:
				t.Fatalf("iter %d: run did not finish in time", iter)
			}
		}

		if err := h.Wait(); err != nil {
			t.Fatalf("iter %d: Wait: %v", iter, err)
		}
		cancel()

		if !equalLines(busLogs, want) {
			t.Fatalf("iter %d: bus log order wrong:\n got: %q\nwant: %q", iter, busLogs, want)
		}

		var modelLogs []string
		if modelRef != nil {
			for _, task := range modelRef.tasks {
				if task.spec.id == "publish" {
					for _, line := range task.logs {
						modelLogs = append(modelLogs, stripSGR(line))
					}
				}
			}
		}
		if !equalLines(modelLogs, want) {
			t.Fatalf("iter %d: model log order wrong:\n got: %q\nwant: %q", iter, modelLogs, want)
		}
	}
}

func equalLines(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
