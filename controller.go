package pipestep

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

type controller struct {
	ctx       context.Context
	cancel    context.CancelFunc
	opts      Options
	tasks     []*taskWrapper
	taskIndex map[string]*taskWrapper

	resultStore *resultStore

	events chan controllerEvent
	// stopped is closed when the run loop exits; task goroutines use it to
	// avoid blocking forever on channels nobody reads anymore.
	stopped chan struct{}
	// teaUpdates carries the small number of messages that can only be
	// expressed in Bubble Tea terms (inline question sessions). It is nil
	// outside TUI mode.
	teaUpdates chan<- tea.Msg
	// bus fans lifecycle events out to views and event taps.
	bus    *eventBus
	done   chan error
	groups map[string]int

	mu           sync.Mutex
	activeErrors []error
	startedAt    time.Time
	// finishedCleanly records that the run loop completed all tasks without
	// cancellation. The final report prints only after a clean finish.
	finishedCleanly bool

	program   *tea.Program
	programMu sync.Mutex
	uiPaused  bool
}

type taskWrapper struct {
	spec       taskSpec
	status     taskStatus
	startedAt  time.Time
	finishedAt time.Time
	cancel     context.CancelFunc
	attempts   int
}

type controllerEvent interface{}

type (
	taskLogEvent struct {
		taskID string
		line   string
	}
	taskProgressEvent struct {
		taskID  string
		percent float64
		note    string
	}
	taskFinishedEvent struct {
		taskID   string
		result   TaskResult
		err      error
		canceled bool
	}
)

func newController(ctx context.Context, specs []taskSpec, opts Options, teaUpdates chan<- tea.Msg, bus *eventBus) *controller {
	cctx, cancel := context.WithCancel(ctx)
	tasks := make([]*taskWrapper, len(specs))
	index := make(map[string]*taskWrapper, len(specs))
	for i, spec := range specs {
		t := &taskWrapper{
			spec:   spec,
			status: taskPending,
		}
		tasks[i] = t
		index[spec.id] = t
	}
	return &controller{
		ctx:         cctx,
		cancel:      cancel,
		opts:        opts,
		tasks:       tasks,
		taskIndex:   index,
		resultStore: newResultStore(),
		events:      make(chan controllerEvent),
		stopped:     make(chan struct{}),
		teaUpdates:  teaUpdates,
		bus:         bus,
		done:        make(chan error, 1),
		groups:      make(map[string]int),
		startedAt:   time.Now(),
	}
}

// deliverEvent hands an event to the run loop, dropping it if the loop has
// already exited (a cancelled or finished run must never wedge task
// goroutines on a channel nobody reads anymore).
func (c *controller) deliverEvent(ev controllerEvent) {
	select {
	case c.events <- ev:
	case <-c.stopped:
	}
}

// setTaskStatus updates a task's status. The controller's run loop is the
// only writer; Summary reads under the same mutex so external observers
// never race.
func (c *controller) setTaskStatus(task *taskWrapper, status taskStatus) {
	c.mu.Lock()
	task.status = status
	c.mu.Unlock()
}

func (c *controller) statusOf(task *taskWrapper) taskStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return task.status
}

// Results returns a snapshot of everything produced so far.
func (c *controller) Results() TaskResult {
	return c.resultStore.Snapshot()
}

// Summary reports run-level progress for external observers.
func (c *controller) Summary() RunSummary {
	c.mu.Lock()
	defer c.mu.Unlock()
	summary := RunSummary{Total: len(c.tasks)}
	for _, task := range c.tasks {
		switch task.status {
		case taskSuccess:
			summary.Completed++
		case taskFailed:
			summary.Failed++
		case taskRunning:
			summary.Running++
		}
	}
	summary.Elapsed = time.Since(c.startedAt)
	return summary
}

func (c *controller) attachProgram(p *tea.Program) {
	c.programMu.Lock()
	defer c.programMu.Unlock()
	c.program = p
}

func (c *controller) Run() {
	// Defers run LIFO: unblock task goroutines first, then publish the
	// result, then close the event bus.
	defer c.bus.close()
	defer c.finish()
	defer close(c.stopped)

	c.bus.publish(RunStarted{})
	c.maybeStartTasks()

	for {
		if c.allTasksCompleted() {
			c.mu.Lock()
			c.finishedCleanly = true
			c.mu.Unlock()
			c.bus.publish(RunFinished{})
			return
		}

		select {
		case <-c.ctx.Done():
			c.cancelRunningTasks()
			c.recordError(c.ctx.Err())
			c.bus.publish(RunFinished{Err: c.ctx.Err(), Canceled: true})
			return
		case ev := <-c.events:
			c.handleEvent(ev)
			c.maybeStartTasks()
		}
	}
}

func (c *controller) handleEvent(ev controllerEvent) {
	switch event := ev.(type) {
	case *taskLogEvent:
		c.bus.publish(TaskLog{ID: event.taskID, Line: event.line})
	case *taskProgressEvent:
		c.bus.publish(TaskProgress{ID: event.taskID, Percent: event.percent, Note: event.note})
	case *taskFinishedEvent:
		c.onTaskFinished(event)
	default:
		// no-op
	}
}

func (c *controller) onTaskFinished(event *taskFinishedEvent) {
	task := c.taskIndex[event.taskID]
	if task == nil {
		return
	}
	c.releaseGroup(task)

	task.finishedAt = time.Now()
	task.cancel = nil
	if event.canceled {
		c.setTaskStatus(task, taskCanceled)
		c.bus.publish(TaskFinished{
			ID:       task.spec.id,
			At:       task.finishedAt,
			Result:   event.result,
			Err:      event.err,
			Canceled: true,
		})
		return
	}

	maxAttempts := task.spec.maxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	if event.err != nil {
		if task.attempts < maxAttempts {
			c.setTaskStatus(task, taskPending)
			task.startedAt = time.Time{}
			task.finishedAt = time.Time{}
			c.bus.publish(TaskLog{
				ID:   task.spec.id,
				Line: fmt.Sprintf("[retry] attempt %d/%d failed: %v", task.attempts, maxAttempts, event.err),
			})
			c.bus.publish(TaskDiagnostic{
				ID:      task.spec.id,
				Message: fmt.Sprintf("retrying attempt %d/%d", task.attempts+1, maxAttempts),
			})
			return
		}
		c.setTaskStatus(task, taskFailed)
		if task.spec.continueOnError && len(event.result) > 0 {
			c.resultStore.Set(event.result)
		}
		c.recordStepError(task.spec.id, task.spec.title, event.err)
	} else {
		c.setTaskStatus(task, taskSuccess)
		c.resultStore.Set(event.result)
	}

	c.bus.publish(TaskFinished{
		ID:       task.spec.id,
		At:       task.finishedAt,
		Result:   event.result,
		Err:      event.err,
		Canceled: event.canceled,
	})

	if event.err != nil {
		// Retries are exhausted at this point, so the task failed
		// terminally: dependents that consume its outputs can never start.
		// Cancel them instead of hanging the run on keys nobody will
		// produce.
		c.cancelBlockedDependents(task)
	}
}

// cancelBlockedDependents walks the dependency graph from a terminally failed
// task and cancels every task that can never start: one that consumes a key
// the failed task would have produced, or one produced by a task canceled for
// the same reason. Cancellation is transitive down the chain, while
// independent branches keep running so parallelism is preserved. Plan
// validation guarantees each key has a single producer, so a terminally failed
// producer can never yield its keys — except for partial results stored via
// continueOnError, which already sit in the result store and do not block.
func (c *controller) cancelBlockedDependents(failed *taskWrapper) {
	queue := []*taskWrapper{failed}
	for len(queue) > 0 {
		producer := queue[0]
		queue = queue[1:]
		for _, task := range c.tasks {
			if isTerminalStatus(c.statusOf(task)) {
				continue
			}
			if !consumesMissingFrom(producer, task, c.resultStore) {
				continue
			}
			c.setTaskStatus(task, taskCanceled)
			task.finishedAt = time.Now()
			c.bus.publish(TaskDiagnostic{
				ID:      task.spec.id,
				Message: fmt.Sprintf("skipped: dependency %q failed", producer.spec.id),
			})
			c.bus.publish(TaskFinished{
				ID:       task.spec.id,
				At:       task.finishedAt,
				Canceled: true,
			})
			queue = append(queue, task)
		}
	}
}

// consumesMissingFrom reports whether task consumes a key produced by
// producer that the result store does not hold. Such a key can never appear:
// the plan gives each key a single producer, and that producer has reached a
// terminal state without storing it.
func consumesMissingFrom(producer, task *taskWrapper, store *resultStore) bool {
	for _, key := range task.spec.consumes {
		if !hasTaskKey(producer.spec.produces, key) {
			continue
		}
		if !store.HasAll([]TaskKey{key}) {
			return true
		}
	}
	return false
}

func hasTaskKey(keys []TaskKey, key TaskKey) bool {
	for _, k := range keys {
		if k == key {
			return true
		}
	}
	return false
}

func isTerminalStatus(status taskStatus) bool {
	switch status {
	case taskSuccess, taskFailed, taskCanceled:
		return true
	default:
		return false
	}
}

func (c *controller) cancelRunningTasks() {
	for _, task := range c.tasks {
		if c.statusOf(task) == taskRunning && task.cancel != nil {
			task.cancel()
			task.cancel = nil
		}
	}
}

func (c *controller) maybeStartTasks() {
	switch c.opts.Mode {
	case Sequential:
		c.maybeStartSequential()
	case Parallel:
		c.maybeStartParallel()
	default:
		c.maybeStartSequential()
	}
}

func (c *controller) maybeStartSequential() {
	if c.hasRunning() {
		return
	}
	for _, task := range c.tasks {
		switch c.statusOf(task) {
		case taskSuccess, taskFailed, taskCanceled:
			continue
		}
		if !c.resultStore.HasAll(task.spec.consumes) {
			if c.statusOf(task) == taskPending {
				c.setTaskStatus(task, taskReady)
				c.bus.publish(TaskDiagnostic{
					ID:      task.spec.id,
					Message: fmt.Sprintf("waiting for dependencies: %v", task.spec.consumes),
				})
			}
			return
		}
		if !c.groupAvailable(task) {
			if c.statusOf(task) == taskPending {
				c.setTaskStatus(task, taskReady)
				c.bus.publish(TaskDiagnostic{
					ID:      task.spec.id,
					Message: fmt.Sprintf("waiting for group %q", task.spec.group),
				})
			}
			return
		}
		c.startTask(task)
		return
	}
}

func (c *controller) maybeStartParallel() {
	for _, task := range c.tasks {
		switch c.statusOf(task) {
		case taskSuccess, taskFailed, taskCanceled, taskRunning:
			continue
		}
		if !c.resultStore.HasAll(task.spec.consumes) {
			if c.statusOf(task) == taskPending {
				c.setTaskStatus(task, taskReady)
				c.bus.publish(TaskDiagnostic{
					ID:      task.spec.id,
					Message: fmt.Sprintf("waiting for dependencies: %v", task.spec.consumes),
				})
			}
			continue
		}
		if !c.groupAvailable(task) {
			if c.statusOf(task) == taskPending {
				c.setTaskStatus(task, taskReady)
				c.bus.publish(TaskDiagnostic{
					ID:      task.spec.id,
					Message: fmt.Sprintf("waiting for group %q", task.spec.group),
				})
			}
			continue
		}
		c.startTask(task)
	}
}

func (c *controller) startTask(task *taskWrapper) {
	if task == nil || c.statusOf(task) == taskRunning {
		return
	}
	if !c.groupAvailable(task) {
		return
	}
	c.acquireGroup(task)
	task.attempts++

	taskCtx, cancel := context.WithCancel(c.ctx)
	if task.spec.timeout > 0 {
		taskCtx, cancel = context.WithTimeout(taskCtx, task.spec.timeout)
	}
	task.cancel = cancel
	c.setTaskStatus(task, taskRunning)
	task.startedAt = time.Now()

	maxAttempts := task.spec.maxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	c.bus.publish(TaskStarted{
		ID:      task.spec.id,
		Title:   task.spec.title,
		Attempt: task.attempts,
		At:      task.startedAt,
	})

	go c.launchTask(taskCtx, task)
}

func (c *controller) launchTask(ctx context.Context, task *taskWrapper) {
	writer := c.opts.Console
	if writer == nil {
		writer = defaultConsoleWriter()
	}
	reporter := &controllerReporter{
		taskID: task.spec.id,
		ctrl:   c,
	}

	defer func() {
		if r := recover(); r != nil {
			c.deliverEvent(&taskFinishedEvent{
				taskID: task.spec.id,
				err:    errors.New("panic in task " + task.spec.id),
			})
		}
	}()

	var (
		result TaskResult
		err    error
	)

	if task.spec.question != nil {
		result, err = c.runQuestion(ctx, task)
	} else {
		sc := newStepContext(writer, c.resultStore, reporter)
		runFn := func() (TaskResult, error) {
			if err := task.spec.run(ctx, sc); err != nil {
				return nil, err
			}
			return sc.Result(), nil
		}
		result, err = captureTaskOutput(runFn, func(line string) {
			if line == "" {
				return
			}
			c.deliverEvent(&taskLogEvent{taskID: task.spec.id, line: line})
		})
	}

	select {
	case <-ctx.Done():
		err := ctx.Err()
		// A per-step timeout is a failure of the step, not a user
		// cancellation; only a canceled run context counts as canceled.
		canceled := !errors.Is(err, context.DeadlineExceeded)
		c.deliverEvent(&taskFinishedEvent{
			taskID:   task.spec.id,
			result:   nil,
			err:      err,
			canceled: canceled,
		})
	default:
		c.deliverEvent(&taskFinishedEvent{
			taskID: task.spec.id,
			result: result,
			err:    err,
		})
	}
}

func (c *controller) runQuestion(ctx context.Context, task *taskWrapper) (TaskResult, error) {
	question := task.spec.question
	if question == nil {
		return nil, errors.New("pipestep: missing question spec")
	}

	c.deliverEvent(&taskProgressEvent{
		taskID:  task.spec.id,
		percent: 0,
		note:    "Waiting for user input",
	})
	inline := question.supportsInline() && c.opts.UseTUI
	if !inline {
		c.deliverEvent(&taskLogEvent{
			taskID: task.spec.id,
			line:   fmt.Sprintf("[question] %s", question.title),
		})
	}

	result, summary, err := c.executeQuestion(ctx, task, question)
	if err != nil {
		return result, err
	}

	if len(summary) == 0 {
		summary = questionSummary(question, result)
	}
	if inline && c.teaUpdates != nil {
		c.teaUpdates <- questionFinishedMsg{
			TaskID:  task.spec.id,
			Summary: append([]string(nil), summary...),
		}
	}
	progressNote := ""
	if len(summary) > 0 && !inline {
		progressNote = summary[0]
	}
	c.deliverEvent(&taskProgressEvent{
		taskID:  task.spec.id,
		percent: 1,
		note:    progressNote,
	})
	for _, line := range summary {
		annotated := line
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "->") {
			annotated = "-> " + line
		}
		c.deliverEvent(&taskLogEvent{
			taskID: task.spec.id,
			line:   annotated,
		})
	}
	return result, nil
}

func (c *controller) executeQuestion(ctx context.Context, task *taskWrapper, question *QuestionSpec) (TaskResult, []string, error) {
	if question.supportsInline() && c.opts.UseTUI {
		return c.runInlineQuestion(ctx, task, question)
	}
	return c.runDetachedQuestion(ctx, task, question)
}

func (c *controller) runDetachedQuestion(ctx context.Context, task *taskWrapper, question *QuestionSpec) (TaskResult, []string, error) {
	paused, pauseErr := c.pauseUI()
	if pauseErr != nil {
		c.deliverEvent(&taskLogEvent{
			taskID: task.spec.id,
			line:   fmt.Sprintf("[pipestep] unable to pause UI: %v", pauseErr),
		})
	}
	if paused {
		defer func() {
			if err := c.resumeUI(); err != nil {
				c.deliverEvent(&taskLogEvent{
					taskID: task.spec.id,
					line:   fmt.Sprintf("[pipestep] unable to resume UI: %v", err),
				})
			}
		}()
	}

	result, summary, err := question.run(ctx, c.resultStore.Snapshot())
	return result, summary, err
}

func (c *controller) runInlineQuestion(ctx context.Context, task *taskWrapper, question *QuestionSpec) (TaskResult, []string, error) {
	form, gather, err := question.inlineBuilder(ctx, c.resultStore.Snapshot())
	if err != nil {
		return nil, nil, err
	}
	if form == nil {
		return nil, nil, fmt.Errorf("pipestep: inline question %s missing form", question.id)
	}

	session := newInlineQuestionSession(task.spec.id, form, gather)
	if c.teaUpdates != nil {
		c.teaUpdates <- questionStartedMsg{
			TaskID:  task.spec.id,
			Title:   question.title,
			Session: session,
		}
	}

	res := session.Wait(ctx)

	if res.err != nil {
		return res.result, res.summary, res.err
	}
	return res.result, res.summary, nil
}

func (c *controller) groupAvailable(task *taskWrapper) bool {
	if task == nil || task.spec.group == "" {
		return true
	}
	return c.groups[task.spec.group] == 0
}

func (c *controller) acquireGroup(task *taskWrapper) {
	if task == nil || task.spec.group == "" {
		return
	}
	c.groups[task.spec.group]++
}

func (c *controller) releaseGroup(task *taskWrapper) {
	if task == nil || task.spec.group == "" {
		return
	}
	if count, ok := c.groups[task.spec.group]; ok {
		if count <= 1 {
			delete(c.groups, task.spec.group)
		} else {
			c.groups[task.spec.group] = count - 1
		}
	}
}

func (c *controller) pauseUI() (bool, error) {
	if !c.opts.UseTUI {
		return false, nil
	}
	c.programMu.Lock()
	defer c.programMu.Unlock()
	if c.program == nil {
		return false, nil
	}
	if c.uiPaused {
		return true, nil
	}
	if err := c.program.ReleaseTerminal(); err != nil {
		return false, err
	}
	c.uiPaused = true
	return true, nil
}

func (c *controller) resumeUI() error {
	c.programMu.Lock()
	defer c.programMu.Unlock()
	if c.program == nil || !c.uiPaused {
		return nil
	}
	if err := c.program.RestoreTerminal(); err != nil {
		return err
	}
	c.program.Send(tea.ClearScreen())
	c.uiPaused = false
	return nil
}

func (c *controller) recordError(err error) {
	if err == nil {
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.activeErrors = append(c.activeErrors, err)
}

// recordStepError stores a failed step's error tagged with its identity so
// Wait can report which step failed.
func (c *controller) recordStepError(id, title string, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.activeErrors = append(c.activeErrors, &StepError{ID: id, Title: title, Err: err})
}

func (c *controller) hasRunning() bool {
	for _, task := range c.tasks {
		if c.statusOf(task) == taskRunning {
			return true
		}
	}
	return false
}

func (c *controller) allTasksCompleted() bool {
	for _, task := range c.tasks {
		switch c.statusOf(task) {
		case taskSuccess, taskFailed, taskCanceled:
			continue
		default:
			return false
		}
	}
	return true
}

func (c *controller) finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	var err error
	if len(c.activeErrors) > 0 {
		err = errors.Join(c.activeErrors...)
	}
	select {
	case c.done <- err:
	default:
	}
}

func (c *controller) Result() error {
	return <-c.done
}

// runFinishedCleanly reports whether the run loop completed all tasks
// without cancellation. The final report prints only after a clean finish.
func (c *controller) runFinishedCleanly() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.finishedCleanly
}

func (c *controller) Cancel() {
	c.cancel()
}

type controllerReporter struct {
	taskID string
	ctrl   *controller
}

func (e *controllerReporter) Progress(percent float64, note string) {
	e.ctrl.deliverEvent(&taskProgressEvent{taskID: e.taskID, percent: percent, note: note})
}
