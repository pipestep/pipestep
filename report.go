package pipestep

import (
	"io"
	"strings"
)

// printFinalReport renders the registered report (WithReport) and writes it
// to w as plain terminal output: borderless, full-width, scrolled by the
// terminal's native scrollback. The renderer shapes its own layout — sections,
// separators, colors — and pipestep prints it as returned. An empty
// (or whitespace-only) result prints nothing; a panicking renderer degrades
// to "no report" so a broken renderer can never take a finished run down
// with it.
func printFinalReport(w io.Writer, opts Options, ctrl *controller) {
	content := strings.TrimRight(renderFinalReport(opts, ctrl), "\n")
	if strings.TrimSpace(content) == "" {
		return
	}
	_, _ = io.WriteString(w, content+"\n")
}

// renderFinalReport calls the user's renderer with a results snapshot.
func renderFinalReport(opts Options, ctrl *controller) (out string) {
	if opts.Report == nil {
		return ""
	}
	defer func() {
		if r := recover(); r != nil {
			out = ""
		}
	}()
	var results TaskResult
	if ctrl != nil {
		results = ctrl.Results()
	}
	return opts.Report(results)
}
