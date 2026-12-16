package clui

import "charm.land/lipgloss/v2"

// Theme defines visual styling knobs for the UI.
type Theme struct {
	AppTitle lipgloss.Style

	// HeaderHint styles secondary chrome: header counters, elapsed
	// time, and key-binding hints.
	HeaderHint lipgloss.Style
	// TaskMeta styles the right-aligned column of the task list
	// (percentages and durations).
	TaskMeta lipgloss.Style

	Panes struct {
		List     lipgloss.Style
		Viewport lipgloss.Style
		Divider  lipgloss.Style
	}

	TaskStatus map[taskStatus]lipgloss.Style
	StatusBar  lipgloss.Style
	Log        lipgloss.Style

	Question struct {
		Title       lipgloss.Style
		Description lipgloss.Style
		Body        lipgloss.Style
		Answer      lipgloss.Style
	}
}

func DefaultTheme() Theme {
	base := Theme{
		AppTitle:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#a5b4fc")),
		HeaderHint: lipgloss.NewStyle().Foreground(lipgloss.Color("#64748b")),
		TaskMeta:   lipgloss.NewStyle().Foreground(lipgloss.Color("#64748b")),
		TaskStatus: map[taskStatus]lipgloss.Style{
			taskPending:  lipgloss.NewStyle().Foreground(lipgloss.Color("#64748b")),
			taskReady:    lipgloss.NewStyle().Foreground(lipgloss.Color("#eab308")),
			taskRunning:  lipgloss.NewStyle().Foreground(lipgloss.Color("#a855f7")),
			taskSuccess:  lipgloss.NewStyle().Foreground(lipgloss.Color("#22c55e")),
			taskFailed:   lipgloss.NewStyle().Foreground(lipgloss.Color("#ef4444")),
			taskCanceled: lipgloss.NewStyle().Foreground(lipgloss.Color("#f97316")),
		},
		StatusBar: lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8")).Background(lipgloss.Color("#111827")).Padding(0, 1),
		Log:       lipgloss.NewStyle().Foreground(lipgloss.Color("#cbd5f5")),
	}

	base.Panes.List = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#334155")).
		Padding(0, 1)

	base.Panes.Viewport = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#334155")).
		Padding(0, 1)

	base.Panes.Divider = lipgloss.NewStyle().Foreground(lipgloss.Color("#475569"))

	base.Question.Title = lipgloss.NewStyle().Foreground(lipgloss.Color("#38bdf8")).Bold(true)
	base.Question.Description = lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8")).MarginLeft(2)
	base.Question.Body = lipgloss.NewStyle().MarginLeft(2)
	base.Question.Answer = lipgloss.NewStyle().Foreground(lipgloss.Color("#34d399")).Bold(true).MarginLeft(2)

	return base
}
