package pipestep

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Captured task output arrives from the console writer already carrying ANSI
// styling. The log pane must pass those lines through untouched (re-styling
// them nests escape sequences inside the sliding viewport, which tears
// frames in some terminals) and apply Theme.Log only to plain lines such as
// scheduler diagnostics.
func TestLogPaneStyling(t *testing.T) {
	// Styles identical to writer.go's newStyledWriter.
	info := lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	success := lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	key := lipgloss.NewStyle().Foreground(lipgloss.Color("12"))
	str := lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	bracket := lipgloss.NewStyle().Foreground(lipgloss.Color("7"))
	punct := lipgloss.NewStyle().Foreground(lipgloss.Color("7"))

	styled := []string{
		info.Render("ready to publish payload-227-processed to staging"),
		success.Render("published successfully"),
		info.Render("release note: asdads"),
		info.Render("Publish Summary:"),
		bracket.Render("{"),
		"  " + key.Render(`"notes"`) + punct.Render(": ") + str.Render(`"asdads"`) + punct.Render(","),
		"  " + key.Render(`"processed"`) + punct.Render(": ") + str.Render(`"payload-227-processed"`) + punct.Render(","),
		"  " + key.Render(`"target"`) + punct.Render(": ") + str.Render(`"staging"`),
		bracket.Render("}"),
	}

	m := newModel([]taskSpec{{id: "publish", title: "Publish"}}, defaultOptions(), make(chan tea.Msg, 64), nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	for _, l := range styled {
		m.Update(taskOutputMsg{ID: "publish", Line: l})
	}
	// A plain (unstyled) line, e.g. a scheduler diagnostic.
	m.Update(taskOutputMsg{ID: "publish", Line: "[scheduler] plain line"})

	got := strings.Split(m.styledLogContent(m.tasks[0]), "\n")
	if len(got) != len(styled)+1 {
		t.Fatalf("line count changed: want %d, got %d", len(styled)+1, len(got))
	}
	for i := range styled {
		if got[i] != styled[i] {
			t.Fatalf("line %d was re-styled:\n want %q\n  got %q", i, styled[i], got[i])
		}
	}
	plain := got[len(got)-1]
	if !strings.Contains(plain, "\x1b[") {
		t.Fatalf("plain line was not styled with Theme.Log: %q", plain)
	}
	if !strings.Contains(plain, "plain line") {
		t.Fatalf("plain line content lost: %q", plain)
	}
}

// The log pane supports two display modes (issue #7): per-step (only the
// selected task's logs, the default) and merged (the whole run's output in
// arrival order, each line prefixed with its step id). The l key toggles
// between them; WithLogView sets the default.
func TestLogViewToggle(t *testing.T) {
	m := newModel([]taskSpec{
		{id: "alpha", title: "Alpha"},
		{id: "beta", title: "Beta"},
	}, defaultOptions(), make(chan tea.Msg, 64), nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	m.Update(taskOutputMsg{ID: "alpha", Line: "alpha one"})
	m.Update(taskOutputMsg{ID: "beta", Line: "beta one"})
	m.Update(taskOutputMsg{ID: "alpha", Line: "alpha two"})

	// Default: per-step — the pane shows only the selected task's logs.
	if m.logView != PerStepLogs {
		t.Fatalf("expected per-step default, got %v", m.logView)
	}
	content := m.viewport.View()
	if !strings.Contains(content, "alpha one") || strings.Contains(content, "beta one") {
		t.Fatalf("expected only the selected task's logs, got:\n%s", content)
	}

	// Toggle to merged: every line appears, arrival order, prefixed by id.
	m.Update(tea.KeyPressMsg(tea.Key{Text: "l"}))
	if m.logView != MergedLogs {
		t.Fatalf("expected merged after l, got %v", m.logView)
	}
	content = m.viewport.View()
	for _, want := range []string{"[alpha] alpha one", "[beta] beta one", "[alpha] alpha two"} {
		if !strings.Contains(content, want) {
			t.Fatalf("expected merged pane to contain %q, got:\n%s", want, content)
		}
	}
	order := strings.Index(content, "alpha one")
	if beta := strings.Index(content, "beta one"); beta < order {
		t.Fatalf("expected arrival order preserved, beta before alpha:\n%s", content)
	}

	// Toggle back to per-step.
	m.Update(tea.KeyPressMsg(tea.Key{Text: "l"}))
	if m.logView != PerStepLogs {
		t.Fatalf("expected per-step after second l, got %v", m.logView)
	}
	if strings.Contains(m.viewport.View(), "[beta] beta one") {
		t.Fatalf("expected per-step pane after toggling back, got:\n%s", m.viewport.View())
	}
}

// WithLogView(MergedLogs) makes merged mode the starting display.
func TestWithLogViewOption(t *testing.T) {
	opts := defaultOptions()
	opts.LogView = MergedLogs
	m := newModel([]taskSpec{{id: "alpha", title: "Alpha"}}, opts, make(chan tea.Msg, 16), nil)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(taskOutputMsg{ID: "alpha", Line: "hello"})

	if m.logView != MergedLogs {
		t.Fatalf("expected merged initial mode, got %v", m.logView)
	}
	if got := m.styledMergedLogContent(); !strings.Contains(got, "[alpha] hello") {
		t.Fatalf("expected merged content with id prefix, got %q", got)
	}
}
