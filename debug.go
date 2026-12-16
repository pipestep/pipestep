package clui

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Temporary diagnostics for the TUI exit-key investigation. Set
// CLUI_TUI_DEBUG=1 to log key messages and runtime lifecycle events to
// clui-tui-debug.log in the system temp directory (the TUI owns the screen,
// so stderr is unusable). Remove once the investigation closes.

var (
	debugOnce sync.Once
	debugFile *os.File
)

func debugLog(format string, args ...any) {
	debugOnce.Do(func() {
		if os.Getenv("CLUI_TUI_DEBUG") == "" {
			return
		}
		path := filepath.Join(os.TempDir(), "clui-tui-debug.log")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return
		}
		debugFile = f
	})
	if debugFile == nil {
		return
	}
	fmt.Fprintf(debugFile, "%s %s\n", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
	debugFile.Sync()
}

// debugLogUpdate records the messages that matter for the exit path: every
// key event plus run/question lifecycle messages. High-frequency messages
// (ticks, progress, captured output) are skipped to keep the log readable.
func debugLogUpdate(msg tea.Msg) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		k := msg.Key()
		debugLog("model key: %T string=%q code=%d text=%q mod=%d", msg, msg.String(), k.Code, k.Text, k.Mod)
	case tickMsg, taskProgressMsg, taskOutputMsg:
	default:
		debugLog("model msg: %T", msg)
	}
}
