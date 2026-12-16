package clui

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// StepFunc describes the signature for simplified steps used by RunSteps.
type StepFunc func(ctx context.Context, step *StepContext) error

// Step represents a simplified unit of work that is easier to wire than a full TaskSpec.
// Steps run sequentially by default and can still declare dependencies via Needs/Provides.
type Step struct {
	ID              string
	Title           string
	Description     string
	Needs           []string
	Provides        []string
	Run             StepFunc
	Group           string
	MaxAttempts     int
	ContinueOnError bool
	Timeout         time.Duration

	question *QuestionSpec
}

// StepOption configures a Step created with NewStep.
type StepOption func(*Step)

// NewStep constructs a Step with the supplied ID and Run function, applying optional StepOptions.
func NewStep(id string, run StepFunc, opts ...StepOption) Step {
	step := Step{
		ID:          strings.TrimSpace(id),
		Run:         run,
		MaxAttempts: 1,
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
		step.Title = title
	}
}

// StepDescription sets the longer description shown beneath the title.
func StepDescription(description string) StepOption {
	return func(step *Step) {
		step.Description = description
	}
}

// StepNeeds declares upstream values that must be present before the step can start.
func StepNeeds(keys ...string) StepOption {
	clean := normalizeKeys(keys)
	return func(step *Step) {
		step.Needs = append(step.Needs, clean...)
	}
}

// StepNeedsKeys declares upstream typed keys this step depends on.
func StepNeedsKeys(keys ...TaskKeyRef) StepOption {
	if len(keys) == 0 {
		return func(step *Step) {}
	}
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		if key == nil {
			continue
		}
		names = append(names, string(key.TaskKey()))
	}
	return StepNeeds(names...)
}

// StepProvides declares which values become available after the step completes.
func StepProvides(keys ...string) StepOption {
	clean := normalizeKeys(keys)
	return func(step *Step) {
		step.Provides = append(step.Provides, clean...)
	}
}

// StepProvidesKeys declares typed keys produced by the step.
func StepProvidesKeys(keys ...TaskKeyRef) StepOption {
	if len(keys) == 0 {
		return func(step *Step) {}
	}
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		if key == nil {
			continue
		}
		names = append(names, string(key.TaskKey()))
	}
	return StepProvides(names...)
}

// StepGroup assigns the step to a named execution group. Only one task within the same group runs at a time in parallel mode.
func StepGroup(name string) StepOption {
	name = strings.TrimSpace(name)
	return func(step *Step) {
		step.Group = name
	}
}

// StepRetries configures the number of attempts for this step (minimum 1).
func StepRetries(attempts int) StepOption {
	if attempts < 1 {
		attempts = 1
	}
	return func(step *Step) {
		step.MaxAttempts = attempts
	}
}

// StepContinueOnError marks the step as ignorable so downstream tasks continue even if it fails.
func StepContinueOnError() StepOption {
	return func(step *Step) {
		if step != nil {
			step.ContinueOnError = true
		}
	}
}

// StepTimeout cancels the step when a single attempt runs longer than d.
// Zero or negative values are ignored (no limit). Each retry gets a fresh timeout.
func StepTimeout(d time.Duration) StepOption {
	return func(step *Step) {
		if step != nil && d > 0 {
			step.Timeout = d
		}
	}
}

// normalizeKeys trims whitespace and filters empty entries.
func normalizeKeys(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out = append(out, key)
	}
	return out
}

// StepQuestion wraps a QuestionSpec so it can be appended to a step sequence.
func StepQuestion(spec QuestionSpec) Step {
	q := spec
	return Step{question: &q}
}

// RunSteps executes a sequence of simplified steps using the default UI runner.
func RunSteps(ctx context.Context, steps []Step, opts ...Option) error {
	specs, err := stepsToSpecs(steps)
	if err != nil {
		return err
	}
	return RunTasksUI(ctx, specs, opts...)
}

// StepContext exposes helpers to read previously produced values, emit progress,
// and register new outputs from a simplified step.
type StepContext struct {
	inputs   TaskInputs
	reporter TaskReporter
	writer   ConsoleWriter
	outputs  map[string]any
}

func newStepContext(ctx context.Context, inputs TaskInputs, reporter TaskReporter) *StepContext {
	writer := WriterFromContext(ctx)
	if writer == nil {
		writer = defaultConsoleWriter()
	}
	return &StepContext{
		inputs:   inputs,
		reporter: reporter,
		writer:   writer,
		outputs:  make(map[string]any),
	}
}

// Inputs returns the underlying TaskInputs for advanced scenarios.
func (sc *StepContext) Inputs() TaskInputs {
	return sc.inputs
}

// Reporter exposes the underlying TaskReporter.
func (sc *StepContext) Reporter() TaskReporter {
	return sc.reporter
}

// Writer exposes the colorized console writer configured for this run.
func (sc *StepContext) Writer() ConsoleWriter {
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

// Get retrieves a previously produced value by key.
func (sc *StepContext) Get(key string) (any, bool) {
	return sc.inputs.Get(TaskKey(key))
}

// Has reports whether a key is present.
func (sc *StepContext) Has(key string) bool {
	_, ok := sc.Get(key)
	return ok
}

// MustGet returns a value and panics if it is missing.
func (sc *StepContext) MustGet(key string) any {
	return sc.inputs.MustGet(TaskKey(key))
}

// Progress forwards structured progress updates to the UI.
func (sc *StepContext) Progress(percent float64, note string) {
	if sc.reporter != nil {
		sc.reporter.Progress(percent, note)
	}
}

// Set records an output value for downstream steps.
func (sc *StepContext) Set(key string, value any) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	if sc.outputs == nil {
		sc.outputs = make(map[string]any)
	}
	sc.outputs[key] = value
}

// SetAll records all key/value pairs as outputs.
func (sc *StepContext) SetAll(values map[string]any) {
	for key, value := range values {
		sc.Set(key, value)
	}
}

// StepSetKey records a typed value for downstream steps.
func StepSetKey[T any](sc *StepContext, key Key[T], value T) {
	if sc == nil {
		return
	}
	sc.Set(key.String(), value)
}

// Result materializes the outputs as a TaskResult for the runner.
func (sc *StepContext) Result() TaskResult {
	if len(sc.outputs) == 0 {
		return nil
	}
	result := make(TaskResult, len(sc.outputs))
	for key, value := range sc.outputs {
		result[TaskKey(key)] = value
	}
	return result
}

// StepAs retrieves and type asserts an upstream value to T.
func StepAs[T any](sc *StepContext, key string) (T, bool) {
	return As[T](sc.inputs, TaskKey(key))
}

// StepMustAs retrieves and asserts a value to T or panics if missing.
func StepMustAs[T any](sc *StepContext, key string) T {
	return MustAs[T](sc.inputs, TaskKey(key))
}

// StepAsKey retrieves a typed value using a Key.
func StepAsKey[T any](sc *StepContext, key Key[T]) (T, bool) {
	return As[T](sc.inputs, key.TaskKey())
}

// StepMustAsKey retrieves a typed value or panics on mismatch.
func StepMustAsKey[T any](sc *StepContext, key Key[T]) T {
	return MustAs[T](sc.inputs, key.TaskKey())
}

// StepGetKey retrieves a typed value using a Key helper.
func StepGetKey[T any](sc *StepContext, key Key[T]) (T, bool) {
	return StepAsKey(sc, key)
}

// StepMustGetKey retrieves a typed value or panics if absent.
func StepMustGetKey[T any](sc *StepContext, key Key[T]) T {
	return StepMustAsKey(sc, key)
}

func stepsToSpecs(steps []Step) ([]TaskSpec, error) {
	if len(steps) == 0 {
		return nil, fmt.Errorf("clui: no steps provided")
	}

	specs := make([]TaskSpec, 0, len(steps))
	for _, step := range steps {
		if step.question != nil {
			specs = append(specs, QuestionTask(*step.question))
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

func (s Step) toTaskSpec() (TaskSpec, error) {
	if s.ID == "" {
		return TaskSpec{}, fmt.Errorf("clui: step missing ID")
	}
	if s.Run == nil {
		return TaskSpec{}, fmt.Errorf("clui: step %q missing Run function", s.ID)
	}

	consumes := make([]TaskKey, 0, len(s.Needs))
	for _, key := range s.Needs {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		consumes = append(consumes, TaskKey(key))
	}

	produces := make([]TaskKey, 0, len(s.Provides))
	for _, key := range s.Provides {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		produces = append(produces, TaskKey(key))
	}

	title := s.Title
	if title == "" {
		title = deriveStepTitle(s.ID)
	}

	return TaskSpec{
		ID:              s.ID,
		Title:           title,
		Description:     s.Description,
		Consumes:        consumes,
		Produces:        produces,
		Group:           s.Group,
		MaxAttempts:     normalizeAttempts(s.MaxAttempts),
		ContinueOnError: s.ContinueOnError,
		Timeout:         s.Timeout,
		Run: func(ctx context.Context, input TaskInputs, reporter TaskReporter) (TaskResult, error) {
			stepCtx := newStepContext(ctx, input, reporter)
			if err := s.Run(ctx, stepCtx); err != nil {
				return nil, err
			}
			return stepCtx.Result(), nil
		},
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
