package clui

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// TaskKey identifies a value produced by a task that other tasks may consume.
type TaskKey string

// TaskResult is a map of produced values keyed by TaskKey.
type TaskResult map[TaskKey]any

// TaskKeyRef exposes the underlying TaskKey value.
type TaskKeyRef interface {
	TaskKey() TaskKey
}

// Key declares a typed identifier used to shuttle values between steps and questions.
type Key[T any] struct {
	name TaskKey
}

// NewKey constructs a typed key. Panics if the name is empty after trimming.
func NewKey[T any](name string) Key[T] {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		panic("clui: key name cannot be empty")
	}
	return Key[T]{name: TaskKey(trimmed)}
}

// MustKey is an alias for NewKey kept for fluent declarations.
func MustKey[T any](name string) Key[T] {
	return NewKey[T](name)
}

// String returns the key name.
func (k Key[T]) String() string {
	return string(k.name)
}

// TaskKey exposes the underlying TaskKey name.
func (k Key[T]) TaskKey() TaskKey {
	return k.name
}

// With pairs the key with a value for quick TaskResult construction.
func (k Key[T]) With(value T) (TaskKey, any) {
	return k.name, any(value)
}

// Get retrieves the typed value from task inputs.
func (k Key[T]) Get(inputs TaskInputs) (T, bool) {
	return As[T](inputs, k.name)
}

// Must retrieves the typed value from task inputs or panics if missing.
func (k Key[T]) Must(inputs TaskInputs) T {
	return MustAs[T](inputs, k.name)
}

// FromStep fetches the typed value from a StepContext.
func (k Key[T]) FromStep(sc *StepContext) (T, bool) {
	return StepAsKey(sc, k)
}

// MustFromStep fetches the typed value from a StepContext or panics if missing.
func (k Key[T]) MustFromStep(sc *StepContext) T {
	return StepMustAsKey(sc, k)
}

// Set assigns the typed value on a StepContext.
func (k Key[T]) Set(step *StepContext, value T) {
	StepSetKey(step, k, value)
}

// From retrieves the typed value from a result map, such as the one returned
// by Handle.Results after a run.
func (k Key[T]) From(results TaskResult) (T, bool) {
	val, ok := results[k.name]
	if !ok {
		var zero T
		return zero, false
	}
	casted, ok := val.(T)
	if !ok {
		var zero T
		return zero, false
	}
	return casted, true
}

// MustFrom retrieves the typed value from a result map or panics if missing
// or of the wrong type.
func (k Key[T]) MustFrom(results TaskResult) T {
	val, ok := k.From(results)
	if !ok {
		panic(fmt.Sprintf("clui: missing or invalid type for key %q", k.name))
	}
	return val
}

// TaskKey implements TaskKeyRef to keep legacy helpers working with typed APIs.
func (k TaskKey) TaskKey() TaskKey {
	return k
}

// TaskRunner is implemented by user defined work units. Implementations may
// produce zero or more TaskResult values. Standard console output (fmt.Print,
// log.Print, etc.) is captured automatically and rendered in the UI. The provided
// TaskReporter can be used to emit structured progress information.
type TaskRunner func(ctx context.Context, in TaskInputs, reporter TaskReporter) (TaskResult, error)

// TaskSpec declares a unit of work for the UI.
type TaskSpec struct {
	ID          string
	Title       string
	Description string

	// Consumes lists result keys required before the task may start.
	Consumes []TaskKey
	// Produces declares which keys this task may return. This is advisory but
	// helps validation and scheduler diagnostics.
	Produces []TaskKey
	// Group ensures only one task in the same named group runs at a time.
	Group string
	// MaxAttempts retries the task up to the specified number of attempts (minimum 1).
	MaxAttempts int
	// ContinueOnError keeps scheduling downstream steps even when the task errors.
	ContinueOnError bool
	// Timeout cancels the task when it runs longer than the duration.
	// Zero (the default) means no limit. Each retry attempt gets a fresh timeout.
	Timeout time.Duration

	Run      TaskRunner
	question *QuestionSpec
}

// TaskInputs provides read-only access to previously produced results.
type TaskInputs struct {
	store *resultStore
}

// NewTaskInputs builds a TaskInputs seeded with the provided results.
func NewTaskInputs(result TaskResult) TaskInputs {
	store := newResultStore()
	store.Set(result)
	return TaskInputs{store: store}
}

// Get returns a previously produced value for key.
func (ti TaskInputs) Get(key TaskKey) (any, bool) {
	if ti.store == nil {
		return nil, false
	}
	val, ok := ti.store.Get(key)
	return val, ok
}

// MustGet returns the value for key or panics if missing.
func (ti TaskInputs) MustGet(key TaskKey) any {
	val, ok := ti.Get(key)
	if !ok {
		panic(fmt.Sprintf("clui: missing or invalid type for input %q", key))
	}
	return val
}

// As retrieves and type asserts to T.
func As[T any](inputs TaskInputs, key TaskKey) (T, bool) {
	var zero T
	val, ok := inputs.Get(key)
	if !ok {
		return zero, false
	}
	casted, ok := val.(T)
	if !ok {
		return zero, false
	}
	return casted, true
}

// MustAs retrieves and asserts to T or panics.
func MustAs[T any](inputs TaskInputs, key TaskKey) T {
	val, ok := As[T](inputs, key)
	if !ok {
		panic(fmt.Sprintf("clui: missing or invalid type for input %q", key))
	}
	return val
}

// TaskReporter streams task updates (e.g. progress) back to the UI.
type TaskReporter interface {
	Progress(percent float64, note string)
}

// Result is a small helper to build TaskResult values.
func Result(pairs map[TaskKey]any) TaskResult {
	return pairs
}

// ResultBuilder incrementally constructs TaskResult values.
type ResultBuilder struct {
	values map[TaskKey]any
}

// NewResultBuilder allocates a new builder.
func NewResultBuilder() *ResultBuilder {
	return &ResultBuilder{
		values: make(map[TaskKey]any),
	}
}

// With records a value for the provided key.
func (b *ResultBuilder) With(key TaskKeyRef, value any) *ResultBuilder {
	if b == nil {
		return nil
	}
	if b.values == nil {
		b.values = make(map[TaskKey]any)
	}
	if key == nil {
		return b
	}
	b.values[key.TaskKey()] = value
	return b
}

// Build materializes the recorded values as a TaskResult.
func (b *ResultBuilder) Build() TaskResult {
	if b == nil || len(b.values) == 0 {
		return nil
	}
	result := make(TaskResult, len(b.values))
	for key, value := range b.values {
		result[key] = value
	}
	return result
}

// BuildResult executes fn against a new ResultBuilder and returns the TaskResult.
func BuildResult(fn func(*ResultBuilder)) TaskResult {
	if fn == nil {
		return nil
	}
	builder := NewResultBuilder()
	fn(builder)
	return builder.Build()
}

// NoResult returns a nil TaskResult to make intent explicit.
func NoResult() TaskResult {
	return nil
}

// QuestionTask wraps a QuestionSpec so it can be interleaved with TaskSpecs.
func QuestionTask(spec QuestionSpec) TaskSpec {
	q := spec // copy so pointer remains valid
	return TaskSpec{
		ID:          spec.ID,
		Title:       spec.Title,
		Description: spec.Description,
		Consumes:    spec.Consumes,
		Produces:    spec.Produces,
		MaxAttempts: 1,
		question:    &q,
	}
}
