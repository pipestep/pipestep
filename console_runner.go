package clui

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

func runConsole(ctx context.Context, specs []TaskSpec, opts Options) error {
	stdout := os.Stdout
	stderr := os.Stderr

	updateCh := make(chan tea.Msg)
	ctrl := newController(ctx, specs, opts, updateCh)

	go ctrl.Run()

	var lastMsg tea.Msg
	for msg := range updateCh {
		switch m := msg.(type) {
		case taskStartedMsg:
			_, _ = fmt.Fprintf(stdout, "-> %s started\n", labelForTask(m.Spec))
		case taskOutputMsg:
			_, _ = fmt.Fprintf(stdout, "[%s] %s\n", m.ID, m.Line)
		case taskProgressMsg:
			if m.Note != "" {
				_, _ = fmt.Fprintf(stdout, ".. %s progress: %.0f%% - %s\n", m.ID, m.Percent*100, m.Note)
			} else {
				_, _ = fmt.Fprintf(stdout, ".. %s progress: %.0f%%\n", m.ID, m.Percent*100)
			}
		case taskFinishedMsg:
			state := "done"
			if m.Canceled {
				state = "canceled"
			} else if m.Err != nil {
				state = fmt.Sprintf("failed: %v", m.Err)
			}
			_, _ = fmt.Fprintf(stdout, "=> %s %s\n", m.ID, state)
		case executorErroredMsg:
			if m.Err != nil {
				_, _ = fmt.Fprintf(stderr, "executor error: %v\n", m.Err)
			}
		}
		lastMsg = msg
	}

	if _, ok := lastMsg.(executorFinishedMsg); ok {
		_, _ = fmt.Fprintln(stdout)
	}

	return ctrl.Result()
}

func labelForTask(spec TaskSpec) string {
	if spec.Title != "" {
		return spec.Title
	}
	return spec.ID
}
