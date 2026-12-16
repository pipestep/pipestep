package clui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// ConsoleWriter renders colorized messages to stdout/stderr so task output appears clearly in the UI.
type ConsoleWriter interface {
	Success(message string)
	Info(message string)
	InfoJSON(title string, payload any)
	Warn(message string)
	WarnErr(message string, err error)
	Error(message string)
	ErrorErr(message string, err error)
}

type styledWriter struct {
	successStyle lipgloss.Style
	infoStyle    lipgloss.Style
	warnStyle    lipgloss.Style
	errorStyle   lipgloss.Style

	jsonKeyStyle         lipgloss.Style
	jsonStringStyle      lipgloss.Style
	jsonNumberStyle      lipgloss.Style
	jsonBoolStyle        lipgloss.Style
	jsonNullStyle        lipgloss.Style
	jsonBracketStyle     lipgloss.Style
	jsonPunctuationStyle lipgloss.Style
}

func newStyledWriter() *styledWriter {
	return &styledWriter{
		successStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		infoStyle:    lipgloss.NewStyle().Foreground(lipgloss.Color("6")),
		warnStyle:    lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
		errorStyle:   lipgloss.NewStyle().Foreground(lipgloss.Color("9")),

		jsonKeyStyle:         lipgloss.NewStyle().Foreground(lipgloss.Color("12")),
		jsonStringStyle:      lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		jsonNumberStyle:      lipgloss.NewStyle().Foreground(lipgloss.Color("13")),
		jsonBoolStyle:        lipgloss.NewStyle().Foreground(lipgloss.Color("5")),
		jsonNullStyle:        lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
		jsonBracketStyle:     lipgloss.NewStyle().Foreground(lipgloss.Color("7")),
		jsonPunctuationStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("7")),
	}
}

func (w *styledWriter) Success(message string) {
	_, _ = fmt.Fprintln(os.Stdout, w.successStyle.Render(message))
}

func (w *styledWriter) Info(message string) {
	_, _ = fmt.Fprintln(os.Stdout, w.infoStyle.Render(message))
}

func (w *styledWriter) InfoJSON(title string, payload any) {
	formatted, err := w.renderJSON(payload)
	if err != nil {
		w.ErrorErr(fmt.Sprintf("failed to render JSON for %s", title), err)
		return
	}
	if strings.TrimSpace(title) != "" {
		_, _ = fmt.Fprintln(os.Stdout, w.infoStyle.Render(fmt.Sprintf("%s:", title)))
	}
	_, _ = fmt.Fprintln(os.Stdout, formatted)
}

func (w *styledWriter) Warn(message string) {
	_, _ = fmt.Fprintln(os.Stderr, w.warnStyle.Render(message))
}

func (w *styledWriter) WarnErr(message string, err error) {
	if err != nil {
		message = fmt.Sprintf("%s: %v", message, err)
	}
	_, _ = fmt.Fprintln(os.Stderr, w.warnStyle.Render(message))
}

func (w *styledWriter) Error(message string) {
	_, _ = fmt.Fprintln(os.Stderr, w.errorStyle.Render(message))
}

func (w *styledWriter) ErrorErr(message string, err error) {
	if err != nil {
		message = fmt.Sprintf("%s: %v", message, err)
	}
	_, _ = fmt.Fprintln(os.Stderr, w.errorStyle.Render(message))
}

func (w *styledWriter) renderJSON(payload any) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var generic any
	if err := json.Unmarshal(data, &generic); err != nil {
		return "", err
	}
	var builder strings.Builder
	w.writeJSONValue(&builder, generic, 0)
	return builder.String(), nil
}

func (w *styledWriter) writeJSONValue(builder *strings.Builder, value any, indent int) {
	switch val := value.(type) {
	case map[string]any:
		if len(val) == 0 {
			builder.WriteString(w.jsonBracketStyle.Render("{}"))
			return
		}
		builder.WriteString(w.jsonBracketStyle.Render("{"))
		builder.WriteString("\n")
		keys := make([]string, 0, len(val))
		for key := range val {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for idx, key := range keys {
			w.writeIndent(builder, indent+1)
			builder.WriteString(w.jsonKeyStyle.Render(fmt.Sprintf("%q", key)))
			builder.WriteString(w.jsonPunctuationStyle.Render(": "))
			w.writeJSONValue(builder, val[key], indent+1)
			if idx < len(keys)-1 {
				builder.WriteString(w.jsonPunctuationStyle.Render(","))
			}
			builder.WriteString("\n")
		}
		w.writeIndent(builder, indent)
		builder.WriteString(w.jsonBracketStyle.Render("}"))
	case []any:
		if len(val) == 0 {
			builder.WriteString(w.jsonBracketStyle.Render("[]"))
			return
		}
		builder.WriteString(w.jsonBracketStyle.Render("["))
		builder.WriteString("\n")
		for idx, item := range val {
			w.writeIndent(builder, indent+1)
			w.writeJSONValue(builder, item, indent+1)
			if idx < len(val)-1 {
				builder.WriteString(w.jsonPunctuationStyle.Render(","))
			}
			builder.WriteString("\n")
		}
		w.writeIndent(builder, indent)
		builder.WriteString(w.jsonBracketStyle.Render("]"))
	case string:
		builder.WriteString(w.jsonStringStyle.Render(fmt.Sprintf("%q", val)))
	case float64:
		builder.WriteString(w.jsonNumberStyle.Render(formatNumber(val)))
	case bool:
		builder.WriteString(w.jsonBoolStyle.Render(strconv.FormatBool(val)))
	case nil:
		builder.WriteString(w.jsonNullStyle.Render("null"))
	default:
		builder.WriteString(w.jsonStringStyle.Render(fmt.Sprintf("%q", val)))
	}
}

func (w *styledWriter) writeIndent(builder *strings.Builder, indent int) {
	for i := 0; i < indent; i++ {
		builder.WriteString("  ")
	}
}

func defaultConsoleWriter() ConsoleWriter {
	return newStyledWriter()
}

// DefaultConsoleWriter returns the built-in colorized writer used by CLUI.
func DefaultConsoleWriter() ConsoleWriter {
	return defaultConsoleWriter()
}

type writerContextKey struct{}

// ContextWithWriter returns a context carrying the supplied writer.
func ContextWithWriter(ctx context.Context, writer ConsoleWriter) context.Context {
	if writer == nil {
		return ctx
	}
	return context.WithValue(ctx, writerContextKey{}, writer)
}

// WriterFromContext extracts the writer from ctx if set.
func WriterFromContext(ctx context.Context) ConsoleWriter {
	if ctx == nil {
		return nil
	}
	if writer, ok := ctx.Value(writerContextKey{}).(ConsoleWriter); ok {
		return writer
	}
	return nil
}

func formatNumber(value float64) string {
	if float64(int64(value)) == value {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}
