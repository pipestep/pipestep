package clui

import (
	"context"
	"sync"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
)

type inlineQuestionResult struct {
	result  TaskResult
	summary []string
	err     error
}

type inlineQuestionSession struct {
	taskID string
	spec   *QuestionSpec
	form   *huh.Form
	gather func() (TaskResult, []string, error)

	resultCh chan inlineQuestionResult

	mu       sync.Mutex
	finished bool
}

func newInlineQuestionSession(taskID string, spec *QuestionSpec, form *huh.Form, gather func() (TaskResult, []string, error)) *inlineQuestionSession {
	session := &inlineQuestionSession{
		taskID:   taskID,
		spec:     spec,
		form:     form,
		gather:   gather,
		resultCh: make(chan inlineQuestionResult, 1),
	}
	return session
}

func (s *inlineQuestionSession) Init() tea.Cmd {
	if s.form == nil {
		return nil
	}
	return s.form.Init()
}

func (s *inlineQuestionSession) Update(msg tea.Msg) (tea.Cmd, bool) {
	if s.form == nil || s.isFinished() {
		return nil, false
	}
	updated, cmd := s.form.Update(msg)
	if f, ok := updated.(*huh.Form); ok {
		s.form = f
	}

	switch s.form.State {
	case huh.StateCompleted:
		s.finish(nil)
	case huh.StateAborted:
		s.finish(huh.ErrUserAborted)
	case huh.StateNormal:
	}

	_, isKey := msg.(tea.KeyMsg)
	return cmd, isKey
}

func (s *inlineQuestionSession) View() string {
	if s.form == nil {
		return ""
	}
	return s.form.View()
}

func (s *inlineQuestionSession) SetWidth(width int) {
	if s.form == nil || width <= 0 {
		return
	}
	s.form = s.form.WithWidth(width)
}

func (s *inlineQuestionSession) Wait(ctx context.Context) inlineQuestionResult {
	select {
	case res, ok := <-s.resultCh:
		if ok {
			return res
		}
		return inlineQuestionResult{}
	case <-ctx.Done():
		s.Cancel(ctx.Err())
		return inlineQuestionResult{err: ctx.Err()}
	}
}

func (s *inlineQuestionSession) Cancel(err error) {
	s.finish(err)
}

func (s *inlineQuestionSession) TaskID() string {
	return s.taskID
}

func (s *inlineQuestionSession) finish(err error) {
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return
	}
	s.finished = true
	s.mu.Unlock()

	var (
		result  TaskResult
		summary []string
		runErr  error
	)
	if err == nil && s.gather != nil {
		result, summary, runErr = s.gather()
		if runErr != nil {
			err = runErr
		}
	}
	s.resultCh <- inlineQuestionResult{
		result:  result,
		summary: summary,
		err:     err,
	}
	close(s.resultCh)
}

func (s *inlineQuestionSession) isFinished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finished
}
