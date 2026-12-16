package clui

import (
	"fmt"
)

// StepError identifies a single failed task and wraps the error it returned.
// [Handle.Wait] and [Pipeline.Run] return an errors.Join containing one
// StepError per failed step, so callers can recover the failing step:
//
//	var stepErr *clui.StepError
//	if errors.As(err, &stepErr) {
//		log.Printf("step %q failed: %v", stepErr.ID, stepErr.Err)
//	}
type StepError struct {
	ID    string
	Title string
	Err   error
}

// Error implements the error interface.
func (e *StepError) Error() string {
	return fmt.Sprintf("step %q: %v", e.ID, e.Err)
}

// Unwrap exposes the underlying task error for errors.Is/errors.As.
func (e *StepError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}
