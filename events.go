package clui

import (
	"sync"
	"time"
)

// Event is a lifecycle notification published by the execution engine while a
// run is in flight. The engine knows nothing about any particular UI: views
// (TUI, console) and callers (via [Handle.Events]) are all subscribers that
// receive these values.
type Event interface {
	isEvent()
}

// RunStarted is published once when execution begins.
type RunStarted struct {
	At time.Time
}

// TaskStarted is published when a task begins an attempt. Attempt is 1-based;
// Reason is non-empty on retries (for example "retry 2/3").
type TaskStarted struct {
	ID      string
	Title   string
	Attempt int
	At      time.Time
	Reason  string
}

// TaskProgress streams structured progress updates for a running task.
type TaskProgress struct {
	ID      string
	Percent float64
	Note    string
}

// TaskLog is one line of captured output from a task.
type TaskLog struct {
	ID   string
	Line string
}

// TaskDiagnostic carries scheduler information for a task, such as dependency
// waits and retry notices.
type TaskDiagnostic struct {
	ID      string
	Message string
}

// TaskFinished is published when a task ends permanently — success, failure,
// or cancellation. It is not published for intermediate retry attempts.
type TaskFinished struct {
	ID       string
	Result   TaskResult
	Err      error
	Canceled bool
	At       time.Time
	Duration time.Duration
}

// RunFinished is published exactly once when the run ends. Err is the
// controller-level error (context cancellation); per-step failures are
// reported through [Handle.Wait] and [StepError] instead.
type RunFinished struct {
	Err      error
	Canceled bool
}

func (RunStarted) isEvent()     {}
func (TaskStarted) isEvent()    {}
func (TaskProgress) isEvent()   {}
func (TaskLog) isEvent()        {}
func (TaskDiagnostic) isEvent() {}
func (TaskFinished) isEvent()   {}
func (RunFinished) isEvent()    {}

// eventBus fans engine events out to every subscriber without ever blocking
// the run: each subscriber owns a buffered channel, and when a subscriber
// falls too far behind its events are dropped rather than stalling execution.
type eventBus struct {
	mu     sync.Mutex
	closed bool
	subs   []chan Event
}

func newEventBus() *eventBus {
	return &eventBus{}
}

// subscribe registers a subscriber and returns its read end. The buffer size
// trades memory against the likelihood of dropped events.
func (b *eventBus) subscribe(buffer int) <-chan Event {
	ch := make(chan Event, buffer)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		// Late subscribers get nothing; the run is already over.
		return ch
	}
	b.subs = append(b.subs, ch)
	return ch
}

// publish delivers ev to every subscriber using non-blocking sends.
func (b *eventBus) publish(ev Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// close closes every subscriber channel. It is safe to call more than once.
func (b *eventBus) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for _, ch := range b.subs {
		close(ch)
	}
}
