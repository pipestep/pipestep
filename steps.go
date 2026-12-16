package clui

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// StepFunc describes the signature for step run functions. Regular console
// output (fmt.Print, log.Print, ...) is captured automatically and shown in
// the UI; use the StepContext helpers for structured progress and results.
type StepFunc func(ctx context.Context, step *StepContext) error

// Step represents a unit of work. Build steps with [NewStep] and the option
// helpers (StepTitle, StepNeeds, StepProvides, ...); the zero value is not
// usable.
type Step struct {
	id              string
	title           string
	description     string
	needs           []TaskKey
	provides        []TaskKey
	run             StepFunc
	group           string
	maxAttempts     int
	continueOnError bool
	timeout         time.Duration

	question *QuestionSpec
}

// StepOption configures a Step created with NewStep.
type StepOption func(*Step)

// NewStep constructs a Step with the supplied ID and Run function, applying
// optional StepOptions.
func NewStep(id string, run StepFunc, opts ...StepOption) Step {
	step := Step{
		id:          strings.TrimSpace(id),
		run:         run,
		maxAttempts: 1,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&step)
		}
	}
	return step
}

// StepTitle overrides the step title shown in the UI.
func StepTitle(title string) StepOption {
	return func(step *Step) {
		step.title = title
	}
}

// StepDescription sets the longer description shown beneath the title.
func StepDescription(description string) StepOption {
	return func(step *Step) {
		step.description = description
	}
}

// StepNeeds declares typed upstream keys this step depends on. The step only
// starts once every key is present in the result store.
func StepNeeds(keys ...TaskKeyRef) StepOption {
	clean := collectKeys(keys)
	return func(step *Step) {
		step.needs = append(step.needs, clean...)
	}
}

// StepProvides declares the typed keys this step may produce. Declarations
// are validated by [Pipeline.Plan]: every consumed key must be provided by
// exactly one step.
func StepProvides(keys ...TaskKeyRef) StepOption {
	clean := collectKeys(keys)
	return func(step *Step) {
		step.provides = append(step.provides, clean...)
	}
}

// StepGroup assigns the step to a named execution group. Only one task within
// the same group runs at a time in parallel mode.
func StepGroup(name string) StepOption {
	name = strings.TrimSpace(name)
	return func(step *Step) {
		step.group = name
	}
}

// StepRetries configures the number of attempts for this step (minimum 1).
func StepRetries(attempts int) StepOption {
	if attempts < 1 {
		attempts = 1
	}
	return func(step *Step) {
		step.maxAttempts = attempts
	}
}

// StepContinueOnError marks the step as ignorable so downstream tasks continue even if it fails.
func StepContinueOnError() StepOption {
	return func(step *Step) {
		if step != nil {
			step.continueOnError = true
		}
	}
}

// StepTimeout cancels the step when a single attempt runs longer than d.
// Zero or negative values are ignored (no limit). Each retry gets a fresh timeout.
func StepTimeout(d time.Duration) StepOption {
	return func(step *Step) {
		if step != nil && d > 0 {
			step.timeout = d
		}
	}
}

func collectKeys(keys []TaskKeyRef) []TaskKey {
	if len(keys) == 0 {
		return nil
	}
	out := make([]TaskKey, 0, len(keys))
	for _, key := range keys {
		if key == nil {
			continue
		}
		out = append(out, key.TaskKey())
	}
	return out
}

// stepQuestion wraps a QuestionSpec as a Step so it can be appended to a
// pipeline with Ask.
func stepQuestion(spec QuestionSpec) Step {
	q := spec // copy so the pointer stays valid
	return Step{question: &q}
}

// StepContext exposes helpers to read upstream values, emit progress and log
// lines, and register typed outputs for downstream steps.
type StepContext struct {
	store    *resultStore
	reporter taskReporter
	writer   ConsoleWriter
	outputs  map[TaskKey]any
}

func newStepContext(ctx context.Context, store *resultStore, reporter taskReporter) *StepContext {
	writer := WriterFromContext(ctx)
	if writer == nil {
		writer = defaultConsoleWriter()
	}
	return &StepContext{
		store:    store,
		reporter: reporter,
		writer:   writer,
		outputs:  make(map[TaskKey]any),
	}
}

// NewTestStepContext builds a StepContext seeded with results, for unit
// testing step functions without running a pipeline:
//
//	sc := clui.NewTestStepContext(clui.TaskResult{key.TaskKey(): "seed"})
//	err := myStepFunc(context.Background(), sc)
//	// inspect sc.Result(), assert on outputs
func NewTestStepContext(seed TaskResult) *StepContext {
	store := newResultStore()
	if len(seed) > 0 {
		store.Set(seed)
	}
	return &StepContext{
		store:   store,
		writer:  defaultConsoleWriter(),
		outputs: make(map[TaskKey]any),
	}
}

func (sc *StepContext) get(key TaskKey) (any, bool) {
	if sc == nil || sc.store == nil {
		return nil, false
	}
	return sc.store.Get(key)
}

func (sc *StepContext) setKey(key TaskKey, value any) {
	if sc == nil || key == "" {
		return
	}
	if sc.outputs == nil {
		sc.outputs = make(map[TaskKey]any)
	}
	sc.outputs[key] = value
}

// Writer exposes the colorized console writer configured for this run.
func (sc *StepContext) Writer() ConsoleWriter {
	if sc == nil {
		return nil
	}
	if sc.writer == nil {
		sc.writer = defaultConsoleWriter()
	}
	return sc.writer
}

// Success prints a green success line.
func (sc *StepContext) Success(message string) {
	sc.Writer().Success(message)
}

// Info prints an informational line.
func (sc *StepContext) Info(message string) {
	sc.Writer().Info(message)
}

// InfoJSON renders a JSON payload with syntax highlighting.
func (sc *StepContext) InfoJSON(title string, payload any) {
	sc.Writer().InfoJSON(title, payload)
}

// Warn prints a warning line.
func (sc *StepContext) Warn(message string) {
	sc.Writer().Warn(message)
}

// WarnErr prints a warning line that includes an error.
func (sc *StepContext) WarnErr(message string, err error) {
	sc.Writer().WarnErr(message, err)
}

// Error prints an error line.
func (sc *StepContext) Error(message string) {
	sc.Writer().Error(message)
}

// ErrorErr prints an error line that includes an error.
func (sc *StepContext) ErrorErr(message string, err error) {
	sc.Writer().ErrorErr(message, err)
}

// Progress forwards structured progress updates to the UI.
func (sc *StepContext) Progress(percent float64, note string) {
	if sc != nil && sc.reporter != nil {
		sc.reporter.Progress(percent, note)
	}
}

// Result materializes the recorded outputs. The pipeline consumes it when the
// step finishes; tests use it to assert what a step produced.
func (sc *StepContext) Result() TaskResult {
	if sc == nil || len(sc.outputs) == 0 {
		return nil
	}
	result := make(TaskResult, len(sc.outputs))
	for key, value := range sc.outputs {
		result[key] = value
	}
	return result
}

// stepsToSpecs converts pipeline steps into internal task specs.
func stepsToSpecs(steps []Step) ([]taskSpec, error) {
	if len(steps) == 0 {
		return nil, fmt.Errorf("clui: no steps provided")
	}

	specs := make([]taskSpec, 0, len(steps))
	for _, step := range steps {
		if step.question != nil {
			question := *step.question
			specs = append(specs, taskSpec{
				id:          question.id,
				title:       question.title,
				description: question.description,
				consumes:    question.consumes,
				produces:    question.produces,
				maxAttempts: 1,
				question:    &question,
			})
			continue
		}
		spec, err := step.toTaskSpec()
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func (s Step) toTaskSpec() (taskSpec, error) {
	if s.id == "" {
		return taskSpec{}, fmt.Errorf("clui: step missing ID")
	}
	if s.run == nil {
		return taskSpec{}, fmt.Errorf("clui: step %q missing Run function", s.id)
	}

	title := s.title
	if title == "" {
		title = deriveStepTitle(s.id)
	}

	return taskSpec{
		id:              s.id,
		title:           title,
		description:     s.description,
		consumes:        s.needs,
		produces:        s.provides,
		group:           s.group,
		maxAttempts:     normalizeAttempts(s.maxAttempts),
		continueOnError: s.continueOnError,
		timeout:         s.timeout,
		run:             s.run,
	}, nil
}

func normalizeAttempts(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

func deriveStepTitle(id string) string {
	if id == "" {
		return ""
	}
	parts := strings.FieldsFunc(id, func(r rune) bool {
		switch r {
		case '-', '_', '.', '/', ':':
			return true
		default:
			return false
		}
	})
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}
