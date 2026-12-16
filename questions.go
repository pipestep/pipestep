package pipestep

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"charm.land/huh/v2"
)

// QuestionSpec declares an interactive prompt that can be interleaved with
// steps. Build one with [Confirm], [Text], [SelectQuestion], or [HuhQuestion]
// and append it to a pipeline with [Pipeline.Ask].
type QuestionSpec struct {
	id            string
	title         string
	consumes      []TaskKey
	produces      []TaskKey
	run           questionRunner
	inlineBuilder inlineFormBuilder
}

type questionRunner func(ctx context.Context, in TaskResult) (TaskResult, []string, error)

type inlineFormBuilder func(ctx context.Context, in TaskResult) (*huh.Form, func() (TaskResult, []string, error), error)

// HuhQuestion builds a QuestionSpec from a function that configures a
// huh.Form. The builder receives a snapshot of the results produced so far
// (read them with Key.From) and returns the form plus a collector that
// translates the answers into a TaskResult and log summary lines.
func HuhQuestion(
	id, title string,
	produces []TaskKey,
	builder func(ctx context.Context, in TaskResult) (*huh.Form, func() (TaskResult, []string, error), error),
) QuestionSpec {
	return QuestionSpec{
		id:            id,
		title:         title,
		produces:      produces,
		inlineBuilder: builder,
		run: func(ctx context.Context, in TaskResult) (TaskResult, []string, error) {
			form, gather, err := builder(ctx, in)
			if err != nil {
				return nil, nil, err
			}
			if form == nil {
				return nil, nil, fmt.Errorf("pipestep: huh question %s missing form", id)
			}
			if err := form.Run(); err != nil {
				return nil, nil, err
			}
			if gather == nil {
				return nil, nil, nil
			}
			return gather()
		},
	}
}

func validateQuestionSpec(spec *QuestionSpec) error {
	if spec == nil {
		return fmt.Errorf("pipestep: question spec is nil")
	}
	if spec.id == "" {
		return fmt.Errorf("pipestep: question missing ID")
	}
	if spec.run == nil {
		return fmt.Errorf("pipestep: question %s missing Run function", spec.id)
	}
	return nil
}

func questionSummary(spec *QuestionSpec, result TaskResult) []string {
	if len(result) == 0 {
		return []string{"No answers recorded."}
	}
	lines := make([]string, 0, len(result))
	if len(spec.produces) > 0 {
		for _, key := range spec.produces {
			if val, ok := result[key]; ok {
				lines = append(lines, fmt.Sprintf("%s = %v", key, val))
			}
		}
	}
	if len(lines) == 0 {
		keys := make([]string, 0, len(result))
		for key := range result {
			keys = append(keys, string(key))
		}
		sort.Strings(keys)
		for _, key := range keys {
			lines = append(lines, fmt.Sprintf("%s = %v", key, result[TaskKey(key)]))
		}
	}
	return lines
}

func (spec *QuestionSpec) supportsInline() bool {
	if spec == nil {
		return false
	}
	return spec.inlineBuilder != nil
}

// ConfirmOption customizes the underlying huh.Confirm field.
type ConfirmOption func(*huh.Confirm)

// ConfirmLabels overrides the yes/no labels for the confirmation prompt.
func ConfirmLabels(affirmative, negative string) ConfirmOption {
	return func(c *huh.Confirm) {
		c.Affirmative(affirmative)
		c.Negative(negative)
	}
}

// ConfirmDescription adds a description beneath the prompt.
func ConfirmDescription(description string) ConfirmOption {
	return func(c *huh.Confirm) {
		c.Description(description)
	}
}

// ConfirmValidate registers a validation function for the confirmation result.
func ConfirmValidate(validate func(bool) error) ConfirmOption {
	return func(c *huh.Confirm) {
		c.Validate(validate)
	}
}

// Confirm creates a boolean prompt that stores the answer under key:
//
//	pipeline.Ask(pipestep.Confirm("approve", "Approval", approvedKey, "Ship it?", true))
func Confirm(id, title string, key Key[bool], prompt string, defaultValue bool, opts ...ConfirmOption) QuestionSpec {
	return HuhQuestion(id, title, []TaskKey{key.TaskKey()}, func(ctx context.Context, in TaskResult) (*huh.Form, func() (TaskResult, []string, error), error) {
		answer := defaultValue
		field := huh.NewConfirm().
			Title(prompt).
			Value(&answer)
		for _, opt := range opts {
			if opt != nil {
				opt(field)
			}
		}

		form := huh.NewForm(huh.NewGroup(field))
		collector := func() (TaskResult, []string, error) {
			result := TaskResult{key.TaskKey(): answer}
			return result, []string{fmt.Sprintf("%s: %t", prompt, answer)}, nil
		}
		return form, collector, nil
	})
}

// InputOption customizes the underlying huh.Input field.
type InputOption func(*huh.Input)

// TextPlaceholder sets the placeholder text.
func TextPlaceholder(placeholder string) InputOption {
	return func(input *huh.Input) {
		input.Placeholder(placeholder)
	}
}

// TextDescription adds helper copy beneath the prompt.
func TextDescription(description string) InputOption {
	return func(input *huh.Input) {
		input.Description(description)
	}
}

// TextSuggestions configures autocomplete suggestions.
func TextSuggestions(suggestions []string) InputOption {
	return func(input *huh.Input) {
		input.Suggestions(suggestions)
	}
}

// TextCharLimit constrains the maximum length of the answer.
func TextCharLimit(limit int) InputOption {
	return func(input *huh.Input) {
		input.CharLimit(limit)
	}
}

// TextValidate registers a validation function for the answer.
func TextValidate(validate func(string) error) InputOption {
	return func(input *huh.Input) {
		input.Validate(validate)
	}
}

// Text creates a single-line text prompt and stores the answer under key:
//
//	pipeline.Ask(pipestep.Text("notes", "Release Notes", notesKey, "Add a note", ""))
func Text(id, title string, key Key[string], prompt string, defaultValue string, opts ...InputOption) QuestionSpec {
	return HuhQuestion(id, title, []TaskKey{key.TaskKey()}, func(ctx context.Context, in TaskResult) (*huh.Form, func() (TaskResult, []string, error), error) {
		answer := defaultValue
		field := huh.NewInput().
			Title(prompt).
			Value(&answer)
		for _, opt := range opts {
			if opt != nil {
				opt(field)
			}
		}

		form := huh.NewForm(huh.NewGroup(field))
		collector := func() (TaskResult, []string, error) {
			display := answer
			if strings.TrimSpace(display) == "" {
				display = "(empty)"
			}
			result := TaskResult{key.TaskKey(): answer}
			return result, []string{fmt.Sprintf("%s: %s", prompt, display)}, nil
		}
		return form, collector, nil
	})
}

// SelectOption customizes the underlying huh.Select field.
type SelectOption func(*huh.Select[string])

// SelectDescription adds helper copy beneath the prompt.
func SelectDescription(description string) SelectOption {
	return func(s *huh.Select[string]) {
		s.Description(description)
	}
}

// SelectValidate registers a validation function for the answer.
func SelectValidate(validate func(string) error) SelectOption {
	return func(s *huh.Select[string]) {
		s.Validate(validate)
	}
}

// SelectQuestion creates a single-choice prompt from a list of options and
// stores the chosen value under key. Each option is both its label and value:
//
//	pipeline.Ask(pipestep.SelectQuestion("target", "Target", targetKey,
//		"Where should we publish?", []string{"staging", "production"}))
func SelectQuestion(id, title string, key Key[string], prompt string, options []string, opts ...SelectOption) QuestionSpec {
	return HuhQuestion(id, title, []TaskKey{key.TaskKey()}, func(ctx context.Context, in TaskResult) (*huh.Form, func() (TaskResult, []string, error), error) {
		if len(options) == 0 {
			return nil, nil, fmt.Errorf("pipestep: select question %q requires at least one option", id)
		}
		var answer string
		huhOptions := make([]huh.Option[string], 0, len(options))
		for _, option := range options {
			huhOptions = append(huhOptions, huh.NewOption(option, option))
		}
		field := huh.NewSelect[string]().
			Title(prompt).
			Options(huhOptions...).
			Value(&answer)
		for _, opt := range opts {
			if opt != nil {
				opt(field)
			}
		}
		form := huh.NewForm(huh.NewGroup(field))
		collector := func() (TaskResult, []string, error) {
			display := answer
			if strings.TrimSpace(display) == "" {
				display = "(none)"
			}
			result := TaskResult{key.TaskKey(): answer}
			return result, []string{fmt.Sprintf("%s: %s", prompt, display)}, nil
		}
		return form, collector, nil
	})
}
