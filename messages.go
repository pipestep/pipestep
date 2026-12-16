package clui

import (
	"time"
)

type taskStartedMsg struct {
	ID     string
	At     time.Time
	Spec   TaskSpec
	Reason string
}

type taskOutputMsg struct {
	ID   string
	Line string
}

type taskProgressMsg struct {
	ID      string
	Percent float64
	Note    string
}

type taskFinishedMsg struct {
	ID       string
	At       time.Time
	Result   TaskResult
	Err      error
	Canceled bool
}

type executorErroredMsg struct {
	Err error
}

type executorFinishedMsg struct{}

// tickMsg is a periodic redraw trigger so spinners, elapsed time, and
// progress stay fresh between controller events.
type tickMsg struct{}

type scheduleDiagnosticsMsg struct {
	TaskID  string
	Message string
}

type questionStartedMsg struct {
	TaskID      string
	Title       string
	Description string
	Session     *inlineQuestionSession
}

type questionFinishedMsg struct {
	TaskID      string
	Title       string
	Description string
	Summary     []string
}
