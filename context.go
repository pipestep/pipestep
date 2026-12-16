package clui

import "context"

type contextKey string

const (
	prompterContextKey contextKey = "clui.prompter"
)

// ContextWithPrompter annotates ctx with the provided Prompter so steps can
// retrieve it with PrompterFromContext.
func ContextWithPrompter(ctx context.Context, p Prompter) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		p = getDefaultPrompter()
	}
	return context.WithValue(ctx, prompterContextKey, p)
}

// PrompterFromContext returns the Prompter associated with ctx or the default one.
func PrompterFromContext(ctx context.Context) Prompter {
	if ctx == nil {
		return getDefaultPrompter()
	}
	if p, ok := ctx.Value(prompterContextKey).(Prompter); ok && p != nil {
		return p
	}
	return getDefaultPrompter()
}
