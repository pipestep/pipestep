package clui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Prompter defines interactive primitives used by tasks and command integrations.
type Prompter interface {
	// Select asks the user to choose one of the provided options and returns the value.
	Select(ctx context.Context, prompt string, options []PromptOption) (string, error)
}

// PromptOption represents a choice presented to the user.
type PromptOption struct {
	Label string
	Value string
}

// PromptSelect is a helper that delegates to the Prompter on ctx (or default).
func PromptSelect(ctx context.Context, prompt string, options []PromptOption) (string, error) {
	return PrompterFromContext(ctx).Select(ctx, prompt, options)
}

var (
	defaultPrompter = NewStdPrompter(os.Stdin, os.Stdout)
	prompterMu      sync.RWMutex
)

// SetDefaultPrompter overrides the package level default used when no Prompter is supplied.
// The previous prompter is returned so callers may restore it after tests.
func SetDefaultPrompter(p Prompter) Prompter {
	prompterMu.Lock()
	defer prompterMu.Unlock()
	prev := defaultPrompter
	if p != nil {
		defaultPrompter = p
	}
	return prev
}

func getDefaultPrompter() Prompter {
	prompterMu.RLock()
	defer prompterMu.RUnlock()
	return defaultPrompter
}

type stdPrompter struct {
	reader *bufio.Reader
	writer io.Writer
	mu     sync.Mutex
}

// NewStdPrompter returns a Prompter that reads from in and writes to out.
func NewStdPrompter(in io.Reader, out io.Writer) Prompter {
	return &stdPrompter{
		reader: bufio.NewReader(in),
		writer: out,
	}
}

func (p *stdPrompter) Select(ctx context.Context, prompt string, options []PromptOption) (string, error) {
	if len(options) == 0 {
		return "", errors.New("clui: select prompt requires at least one option")
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	_, _ = fmt.Fprintf(p.writer, "%s\n", prompt)
	for idx, opt := range options {
		label := opt.Label
		if label == "" {
			label = opt.Value
		}
		_, _ = fmt.Fprintf(p.writer, "  [%d] %s\n", idx+1, label)
	}
	_, _ = fmt.Fprint(p.writer, "> ")

	for {
		line, err := p.readLine(ctx)
		if err != nil {
			return "", err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			_, _ = fmt.Fprint(p.writer, "Please enter a selection: ")
			continue
		}

		// numeric selection
		if idx, err := strconv.Atoi(line); err == nil && idx >= 1 && idx <= len(options) {
			return options[idx-1].Value, nil
		}

		// match on value directly
		for _, opt := range options {
			if opt.Value == line {
				return opt.Value, nil
			}
		}
		_, _ = fmt.Fprint(p.writer, "Invalid selection, try again: ")
	}
}

func (p *stdPrompter) readLine(ctx context.Context) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := p.reader.ReadString('\n')
		if err == io.EOF {
			line = strings.TrimRight(line, "\n\r")
		}
		ch <- result{line: line, err: err}
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-ch:
		if res.err != nil && !errors.Is(res.err, io.EOF) {
			return "", res.err
		}
		return strings.TrimSpace(res.line), nil
	}
}
