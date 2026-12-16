package pipestep

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestModelViewLifecycle drives the Bubble Tea model through a full run using
// the v2 API (View returns tea.View) to confirm rendering and message handling
// still work after the charm.land v2 migration. The model never invokes
// taskSpec.run, so specs here only need IDs.
func TestModelViewLifecycle(t *testing.T) {
	updates := make(chan tea.Msg, 16)
	specs := []taskSpec{
		{id: "alpha", title: "Alpha"},
		{id: "beta", title: "Beta", consumes: []TaskKey{"x"}},
	}
	m := newModel(specs, defaultOptions(), updates, nil)

	// Initial view before the program has a size.
	if v := m.View(); v.Content == "" {
		t.Fatal("expected non-empty initializing view")
	}

	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// Drive task lifecycle messages.
	m.Update(taskStartedMsg{ID: "alpha", At: time.Now()})
	m.Update(taskOutputMsg{ID: "alpha", Line: "working"})
	m.Update(taskProgressMsg{ID: "alpha", Percent: 0.5, Note: "halfway"})

	if v := m.View(); v.Content == "" {
		t.Fatal("expected non-empty view after task activity")
	}

	m.Update(taskFinishedMsg{ID: "alpha", At: time.Now()})
	if v := m.View(); v.Content == "" {
		t.Fatal("expected non-empty view after task completion")
	}

	// Alt-screen toggle should be reflected on the returned view.
	m.opts.UseAltScreen = true
	if v := m.View(); !v.AltScreen {
		t.Fatal("expected AltScreen to be set on view")
	}
}

// TestModelRendersPolishedUI verifies the refreshed layout: a header with
// the title and status counters, per-task meta (percent while running,
// duration once finished), and a default overall-progress footer.
func TestModelRendersPolishedUI(t *testing.T) {
	updates := make(chan tea.Msg, 16)
	opts := defaultOptions()
	opts.Title = "Demo"
	m := newModel([]taskSpec{{id: "alpha", title: "Alpha step"}}, opts, updates, nil)

	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(taskStartedMsg{ID: "alpha", At: time.Now()})
	m.Update(taskOutputMsg{ID: "alpha", Line: "working"})
	m.Update(taskProgressMsg{ID: "alpha", Percent: 0.42, Note: "halfway"})

	running := m.View().Content
	for _, want := range []string{"Demo", "Alpha step", "42%"} {
		if !strings.Contains(running, want) {
			t.Fatalf("expected running view to contain %q, got:\n%s", want, running)
		}
	}

	finishedAt := time.Now().Add(2 * time.Second)
	m.Update(taskFinishedMsg{ID: "alpha", At: finishedAt})

	done := m.View().Content
	for _, want := range []string{"Demo", "Alpha step", "✓1", "1/1"} {
		if !strings.Contains(done, want) {
			t.Fatalf("expected finished view to contain %q, got:\n%s", want, done)
		}
	}

	// A custom status bar replaces the default footer content.
	custom := defaultOptions()
	custom.StatusBar = func(summary RunSummary) string {
		return "custom-status"
	}
	cm := newModel([]taskSpec{{id: "alpha", title: "Alpha"}}, custom, updates, nil)
	cm.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	cm.Update(taskStartedMsg{ID: "alpha", At: time.Now()})
	if v := cm.View().Content; !strings.Contains(v, "custom-status") {
		t.Fatalf("expected custom status bar, got:\n%s", v)
	}
}

func TestTruncateText(t *testing.T) {
	if got := truncateText("hello", 10); got != "hello" {
		t.Fatalf("expected unchanged string, got %q", got)
	}
	if got := truncateText("héllo", 4); got != "hél…" {
		t.Fatalf("expected rune-safe truncation, got %q", got)
	}
	if got := truncateText("abc", 0); got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
}
