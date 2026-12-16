package clui

import "time"

// ExecutionMode controls how tasks are scheduled.
type ExecutionMode int

const (
	Sequential ExecutionMode = iota
	Parallel
)

// Options configures a pipeline run (see the With* helpers).
type Options struct {
	Mode         ExecutionMode
	LogCapacity  int
	Theme        Theme
	StatusBar    StatusBarRenderer
	Title        string
	AutoExit     bool
	UseTUI       bool
	UseAltScreen bool
	MaxHeight    int
	Prompter     Prompter
	Console      ConsoleWriter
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

// WithTheme overrides visual defaults.
func WithTheme(theme Theme) Option {
	return func(o *Options) { o.Theme = theme }
}

// WithStatusBar registers a footer renderer.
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

// WithPrompter sets the interactive backend used by tasks.
func WithPrompter(p Prompter) Option {
	return func(o *Options) {
		o.Prompter = p
	}
}

// WithConsoleWriter sets the colorized console writer used by steps and tasks.
func WithConsoleWriter(writer ConsoleWriter) Option {
	return func(o *Options) {
		o.Console = writer
	}
}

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
		Theme:        DefaultTheme(),
		Title:        "Task Runner",
		AutoExit:     true,
		UseTUI:       true,
		UseAltScreen: false,
		MaxHeight:    28,
		Prompter:     getDefaultPrompter(),
		Console:      defaultConsoleWriter(),
	}
}
