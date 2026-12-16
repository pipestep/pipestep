package clui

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

	events  chan controllerEvent
	updates chan<- tea.Msg
	done    chan error
	groups  map[string]int

	mu           sync.Mutex
	activeErrors []error
	startedAt    time.Time

	program   *tea.Program
	programMu sync.Mutex
	uiPaused  bool
}

type taskWrapper struct {
	spec       TaskSpec
	status     taskStatus
	startedAt  time.Time
	finishedAt time.Time
	cancel     context.CancelFunc
	result     TaskResult
	err        error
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

func newController(ctx context.Context, specs []TaskSpec, opts Options, updates chan<- tea.Msg) *controller {
	cctx, cancel := context.WithCancel(ctx)
	tasks := make([]*taskWrapper, len(specs))
	index := make(map[string]*taskWrapper, len(specs))
	for i, spec := range specs {
		t := &taskWrapper{
			spec:   spec,
			status: taskPending,
		}
		tasks[i] = t
		index[spec.ID] = t
	}
	return &controller{
		ctx:         cctx,
		cancel:      cancel,
		opts:        opts,
		tasks:       tasks,
		taskIndex:   index,
		resultStore: newResultStore(),
		events:      make(chan controllerEvent),
		updates:     updates,
		done:        make(chan error, 1),
		groups:      make(map[string]int),
		startedAt:   time.Now(),
	}
}

func (c *controller) attachProgram(p *tea.Program) {
	c.programMu.Lock()
	defer c.programMu.Unlock()
	c.program = p
}

func (c *controller) Run() {
	defer close(c.updates)
	defer c.finish()

	c.maybeStartTasks()

	for {
		if c.allTasksCompleted() {
			c.updates <- executorFinishedMsg{}
			return
		}

		select {
		case <-c.ctx.Done():
			c.cancelRunningTasks()
			c.recordError(c.ctx.Err())
			c.updates <- executorErroredMsg{Err: c.ctx.Err()}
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
		c.updates <- taskOutputMsg{ID: event.taskID, Line: event.line}
	case *taskProgressEvent:
		c.updates <- taskProgressMsg{ID: event.taskID, Percent: event.percent, Note: event.note}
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
	task.result = event.result
	task.err = event.err

	if event.canceled {
		task.status = taskCanceled
		c.updates <- taskFinishedMsg{
			ID:       task.spec.ID,
			At:       task.finishedAt,
			Result:   event.result,
			Err:      event.err,
			Canceled: true,
		}
		return
	}

	maxAttempts := task.spec.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	if event.err != nil {
		if task.attempts < maxAttempts {
			task.status = taskPending
			task.result = nil
			task.err = nil
			task.startedAt = time.Time{}
			task.finishedAt = time.Time{}
			c.updates <- taskOutputMsg{
				ID:   task.spec.ID,
				Line: fmt.Sprintf("[retry] attempt %d/%d failed: %v", task.attempts, maxAttempts, event.err),
			}
			c.updates <- scheduleDiagnosticsMsg{
				TaskID:  task.spec.ID,
				Message: fmt.Sprintf("retrying attempt %d/%d", task.attempts+1, maxAttempts),
			}
			return
		}
		task.status = taskFailed
		if task.spec.ContinueOnError && len(event.result) > 0 {
			c.resultStore.Set(event.result)
		}
		c.recordError(event.err)
	} else {
		task.status = taskSuccess
		c.resultStore.Set(event.result)
	}

	c.updates <- taskFinishedMsg{
		ID:       task.spec.ID,
		At:       task.finishedAt,
		Result:   event.result,
		Err:      event.err,
		Canceled: event.canceled,
	}
}

func (c *controller) cancelRunningTasks() {
	for _, task := range c.tasks {
		if task.status == taskRunning && task.cancel != nil {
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
		if task.status == taskSuccess || task.status == taskFailed || task.status == taskCanceled {
			continue
		}
		if !c.resultStore.HasAll(task.spec.Consumes) {
			if task.status == taskPending {
				task.status = taskReady
				c.updates <- scheduleDiagnosticsMsg{
					TaskID:  task.spec.ID,
					Message: fmt.Sprintf("waiting for dependencies: %v", task.spec.Consumes),
				}
			}
			return
		}
		if !c.groupAvailable(task) {
			if task.status == taskPending {
				task.status = taskReady
				c.updates <- scheduleDiagnosticsMsg{
					TaskID:  task.spec.ID,
					Message: fmt.Sprintf("waiting for group %q", task.spec.Group),
				}
			}
			return
		}
		c.startTask(task)
		return
	}
}

func (c *controller) maybeStartParallel() {
	for _, task := range c.tasks {
		if task.status == taskSuccess || task.status == taskFailed || task.status == taskCanceled || task.status == taskRunning {
			continue
		}
		if !c.resultStore.HasAll(task.spec.Consumes) {
			if task.status == taskPending {
				task.status = taskReady
				c.updates <- scheduleDiagnosticsMsg{
					TaskID:  task.spec.ID,
					Message: fmt.Sprintf("waiting for dependencies: %v", task.spec.Consumes),
				}
			}
			continue
		}
		if !c.groupAvailable(task) {
			if task.status == taskPending {
				task.status = taskReady
				c.updates <- scheduleDiagnosticsMsg{
					TaskID:  task.spec.ID,
					Message: fmt.Sprintf("waiting for group %q", task.spec.Group),
				}
			}
			continue
		}
		c.startTask(task)
	}
}

func (c *controller) startTask(task *taskWrapper) {
	if task == nil || task.status == taskRunning {
		return
	}
	if !c.groupAvailable(task) {
		return
	}
	c.acquireGroup(task)
	task.attempts++

	taskCtx, cancel := context.WithCancel(c.ctx)
	task.cancel = cancel
	task.status = taskRunning
	task.startedAt = time.Now()

	maxAttempts := task.spec.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	reason := ""
	if task.attempts > 1 && maxAttempts > 1 {
		reason = fmt.Sprintf("retry %d/%d", task.attempts, maxAttempts)
	}

	c.updates <- taskStartedMsg{
		ID:     task.spec.ID,
		At:     task.startedAt,
		Spec:   task.spec,
		Reason: reason,
	}

	go c.launchTask(taskCtx, task)
}

func (c *controller) launchTask(ctx context.Context, task *taskWrapper) {
	ctx = ContextWithPrompter(ctx, c.opts.Prompter)
	writer := c.opts.Console
	if writer == nil {
		writer = defaultConsoleWriter()
	}
	ctx = ContextWithWriter(ctx, writer)
	reporter := &controllerReporter{
		taskID: task.spec.ID,
		out:    c.events,
	}

	defer func() {
		if r := recover(); r != nil {
			c.events <- &taskFinishedEvent{
				taskID: task.spec.ID,
				err:    errors.New("panic in task " + task.spec.ID),
			}
		}
	}()

	var (
		result TaskResult
		err    error
	)

	if task.spec.question != nil {
		result, err = c.runQuestion(ctx, task)
	} else {
		runFn := func() (TaskResult, error) {
			return task.spec.Run(ctx, TaskInputs{store: c.resultStore}, reporter)
		}
		result, err = captureTaskOutput(runFn, func(line string) {
			if line == "" {
				return
			}
			c.events <- &taskLogEvent{taskID: task.spec.ID, line: line}
		})
	}

	select {
	case <-ctx.Done():
		c.events <- &taskFinishedEvent{
			taskID:   task.spec.ID,
			result:   nil,
			err:      ctx.Err(),
			canceled: true,
		}
	default:
		c.events <- &taskFinishedEvent{
			taskID: task.spec.ID,
			result: result,
			err:    err,
		}
	}
}

func (c *controller) runQuestion(ctx context.Context, task *taskWrapper) (TaskResult, error) {
	question := task.spec.question
	if question == nil {
		return nil, errors.New("clui: missing question spec")
	}

	c.events <- &taskProgressEvent{
		taskID:  task.spec.ID,
		percent: 0,
		note:    "Waiting for user input",
	}
	inline := question.supportsInline() && c.opts.UseTUI
	if !inline {
		c.events <- &taskLogEvent{
			taskID: task.spec.ID,
			line:   fmt.Sprintf("[question] %s", question.Title),
		}
	}

	result, summary, err := c.executeQuestion(ctx, task, question)
	if err != nil {
		return result, err
	}

	if len(summary) == 0 {
		summary = questionSummary(question, result)
	}
	if inline {
		c.updates <- questionFinishedMsg{
			TaskID:      task.spec.ID,
			Title:       question.Title,
			Description: question.Description,
			Summary:     append([]string(nil), summary...),
		}
	}
	progressNote := ""
	if len(summary) > 0 && !inline {
		progressNote = summary[0]
	}
	c.events <- &taskProgressEvent{
		taskID:  task.spec.ID,
		percent: 1,
		note:    progressNote,
	}
	for _, line := range summary {
		annotated := line
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "->") {
			annotated = "-> " + line
		}
		c.events <- &taskLogEvent{
			taskID: task.spec.ID,
			line:   annotated,
		}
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
		c.events <- &taskLogEvent{
			taskID: task.spec.ID,
			line:   fmt.Sprintf("[clui] unable to pause UI: %v", pauseErr),
		}
	}
	if paused {
		defer func() {
			if err := c.resumeUI(); err != nil {
				c.events <- &taskLogEvent{
					taskID: task.spec.ID,
					line:   fmt.Sprintf("[clui] unable to resume UI: %v", err),
				}
			}
		}()
	}

	result, summary, err := question.Run(ctx, TaskInputs{store: c.resultStore})
	return result, summary, err
}

func (c *controller) runInlineQuestion(ctx context.Context, task *taskWrapper, question *QuestionSpec) (TaskResult, []string, error) {
	form, gather, err := question.inlineBuilder(ctx, TaskInputs{store: c.resultStore})
	if err != nil {
		return nil, nil, err
	}
	if form == nil {
		return nil, nil, fmt.Errorf("clui: inline question %s missing form", question.ID)
	}

	session := newInlineQuestionSession(task.spec.ID, question, form, gather)
	c.updates <- questionStartedMsg{
		TaskID:      task.spec.ID,
		Title:       question.Title,
		Description: question.Description,
		Session:     session,
	}

	res := session.Wait(ctx)

	if res.err != nil {
		return res.result, res.summary, res.err
	}
	return res.result, res.summary, nil
}

func (c *controller) groupAvailable(task *taskWrapper) bool {
	if task == nil || task.spec.Group == "" {
		return true
	}
	return c.groups[task.spec.Group] == 0
}

func (c *controller) acquireGroup(task *taskWrapper) {
	if task == nil || task.spec.Group == "" {
		return
	}
	c.groups[task.spec.Group]++
}

func (c *controller) releaseGroup(task *taskWrapper) {
	if task == nil || task.spec.Group == "" {
		return
	}
	if count, ok := c.groups[task.spec.Group]; ok {
		if count <= 1 {
			delete(c.groups, task.spec.Group)
		} else {
			c.groups[task.spec.Group] = count - 1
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

func (c *controller) hasRunning() bool {
	for _, task := range c.tasks {
		if task.status == taskRunning {
			return true
		}
	}
	return false
}

func (c *controller) allTasksCompleted() bool {
	for _, task := range c.tasks {
		switch task.status {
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

func (c *controller) Cancel() {
	c.cancel()
}

type controllerReporter struct {
	taskID string
	out    chan<- controllerEvent
}

func (e *controllerReporter) Progress(percent float64, note string) {
	e.out <- &taskProgressEvent{taskID: e.taskID, percent: percent, note: note}
}
