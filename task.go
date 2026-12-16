package clui

import (
	"fmt"
	"strings"
	"time"
)

// TaskKey identifies a value produced by a step that other steps may consume.
// Keys are normally declared with [NewKey]; the raw type only appears in
// result maps.
type TaskKey string

// TaskResult is a map of produced values keyed by TaskKey. It is returned by
// [Handle.Results] and read with [Key.From].
type TaskResult map[TaskKey]any

// TaskKeyRef exposes the underlying TaskKey value. Implemented by [Key] and
// TaskKey; used by the typed step options (StepNeeds, StepProvides).
type TaskKeyRef interface {
	TaskKey() TaskKey
}

// Key declares a typed identifier used to shuttle values between steps and
// questions. Declare keys once, at package level:
//
//	var artifactKey = clui.NewKey[[]byte]("build.artifact")
//
// …then write with artifactKey.Set(step, value) and read with
// artifactKey.FromStep(step), artifactKey.From(handle.Results()), or
// artifactKey.MustFromStep(step).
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

// String returns the key name.
func (k Key[T]) String() string {
	return string(k.name)
}

// TaskKey exposes the underlying TaskKey name.
func (k Key[T]) TaskKey() TaskKey {
	return k.name
}

// Set assigns the typed value on a StepContext.
func (k Key[T]) Set(step *StepContext, value T) {
	step.setKey(k.name, value)
}

// FromStep fetches the typed value from a StepContext.
func (k Key[T]) FromStep(sc *StepContext) (T, bool) {
	val, ok := sc.get(k.name)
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

// MustFromStep fetches the typed value from a StepContext or panics if
// missing or of the wrong type.
func (k Key[T]) MustFromStep(sc *StepContext) T {
	val, ok := k.FromStep(sc)
	if !ok {
		panic(fmt.Sprintf("clui: missing or invalid type for key %q", k.name))
	}
	return val
}

// From retrieves the typed value from a result map, such as the one returned
// by [Handle.Results].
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

// TaskKey implements TaskKeyRef so raw keys work with the typed options too.
func (k TaskKey) TaskKey() TaskKey {
	return k
}

// taskSpec is the internal, engine-facing form of a step. It is not part of
// the public API: steps are declared with [NewStep] and the pipeline builder.
type taskSpec struct {
	id              string
	title           string
	description     string
	consumes        []TaskKey
	produces        []TaskKey
	group           string
	maxAttempts     int
	continueOnError bool
	timeout         time.Duration
	run             StepFunc
	question        *QuestionSpec
}

// taskReporter streams task updates (e.g. progress) back to the UI.
type taskReporter interface {
	Progress(percent float64, note string)
}
