package pipestep

import "time"

// ExecutionMode controls how tasks are scheduled.
type ExecutionMode int

const (
	Sequential ExecutionMode = iota
	Parallel
)

// LogView selects which logs the TUI's right pane shows. Toggle at runtime
// with the l key.
type LogView int

const (
	// PerStepLogs shows only the selected step's logs (default).
	PerStepLogs LogView = iota
	// MergedLogs shows every step's logs in arrival order, each line
	// prefixed with its step id (matching the console runner's format).
	MergedLogs
)

// Options configures a pipeline run (see the With* helpers).
type Options struct {
	Mode         ExecutionMode
	LogCapacity  int
	LogView      LogView
	Theme        Theme
	StatusBar    StatusBarRenderer
	Title        string
	AutoExit     bool
	UseTUI       bool
	UseAltScreen bool
	MaxHeight    int
	Console      ConsoleWriter
	Report       ReportRenderer
}

// Option mutates Options.
type Option func(*Options)

// WithExecutionMode sets sequential or parallel scheduling.
func WithExecutionMode(mode ExecutionMode) Option {
	return func(o *Options) { o.Mode = mode }
}

// WithLogCapacity limits the number of log lines retained per task. Zero means unlimited.
func WithLogCapacity(lines int) Option {
	return func(o *Options) { o.LogCapacity = lines }
}

// WithLogView sets the default log display mode for the TUI's right pane:
// PerStepLogs (default) shows only the selected step's logs, MergedLogs shows
// the whole run's output interleaved in arrival order with each line prefixed
// by its step id. The l key toggles the mode at runtime.
func WithLogView(view LogView) Option {
	return func(o *Options) { o.LogView = view }
}

// WithTheme overrides visual defaults.
func WithTheme(theme Theme) Option {
	return func(o *Options) { o.Theme = theme }
}

// WithStatusBar registers a footer renderer. While the final report is on
// screen (WithReport), the report's own slim footer replaces it: progress
// and run counts are noise on the finished output — put anything report-
// specific in the report renderer instead.
func WithStatusBar(renderer StatusBarRenderer) Option {
	return func(o *Options) { o.StatusBar = renderer }
}

// WithTitle sets a heading rendered above the UI panes.
func WithTitle(title string) Option {
	return func(o *Options) { o.Title = title }
}

// WithAutoExit toggles whether the UI exits automatically when all tasks complete.
// When disabled, the UI stays open and prompts the user to press Enter or Ctrl+C.
func WithAutoExit(enabled bool) Option {
	return func(o *Options) { o.AutoExit = enabled }
}

// WithTUI toggles the Bubble Tea interface on or off.
func WithTUI(enabled bool) Option {
	return func(o *Options) { o.UseTUI = enabled }
}

// WithAltScreen toggles Bubble Tea's use of the alternate screen buffer.
func WithAltScreen(enabled bool) Option {
	return func(o *Options) { o.UseAltScreen = enabled }
}

// WithMaxHeight constrains the rendered UI height.
func WithMaxHeight(height int) Option {
	return func(o *Options) {
		if height > 0 {
			o.MaxHeight = height
		}
	}
}

// WithConsoleWriter sets the colorized console writer used by steps and tasks.
func WithConsoleWriter(writer ConsoleWriter) Option {
	return func(o *Options) {
		o.Console = writer
	}
}

// WithReport registers a final report renderer for TUI mode. When the run
// finishes normally, the renderer is called with a snapshot of the produced
// results and its output takes over the TUI frame — full width, borderless,
// no chrome — and is only as tall as the rendered text needs; longer reports
// scroll within the frame. Shape its layout (sections, separators, colors) in
// the renderer. The UI then waits for the usual exit key, overriding
// auto-exit so the report can be read. Navigation keys scroll and page
// through it; b (or h / left arrow) goes back to the task view with the run's
// final state, and r brings the report back. Return an empty (or
// whitespace-only) string to keep the normal completion flow instead. The
// report is ignored in console mode (WithTUI(false)).
func WithReport(render ReportRenderer) Option {
	return func(o *Options) {
		o.Report = render
	}
}

// ReportRenderer renders the final report from the results produced by the
// run. Return any string block — plain text or lipgloss-styled — that the TUI
// displays full width and without chrome when the run finishes, sized to the
// text it needs.
type ReportRenderer func(results TaskResult) string

// StatusBarRenderer renders a summary string about the current run.
type StatusBarRenderer func(summary RunSummary) string

// RunSummary captures controller level stats for the status bar.
type RunSummary struct {
	Completed int
	Failed    int
	Running   int
	Total     int
	Elapsed   time.Duration
}

func defaultOptions() Options {
	return Options{
		Mode:         Sequential,
		LogView:      PerStepLogs,
		Theme:        DefaultTheme(),
		Title:        "Task Runner",
		AutoExit:     true,
		UseTUI:       true,
		UseAltScreen: false,
		MaxHeight:    28,
		Console:      defaultConsoleWriter(),
	}
}
