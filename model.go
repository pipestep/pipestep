package pipestep

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type model struct {
	opts       Options
	tasks      []*taskView
	taskLookup map[string]*taskView

	controller    *controller
	updates       <-chan tea.Msg
	updatesClosed bool
	// listening is true while a listenCmd goroutine waits on updates.
	// Only one listener may be pending: concurrent readers of a channel
	// hand their results to the event loop in scheduling order, which
	// scrambles engine messages (log lines arriving out of order).
	listening bool

	width  int
	height int
	ready  bool

	selected   int
	pinned     bool
	lastActive string

	// logView is the current log display mode (toggled with l); mergedLogs
	// accumulates every task's output lines in arrival order so merged mode
	// can show the whole run's output in one place.
	logView    LogView
	mergedLogs []mergedLogLine

	viewport       viewport.Model
	summary        RunSummary
	started        time.Time
	titleHeight    int
	footerHeight   int
	footerView     string
	waitingForExit bool
	progressBar    progress.Model

	question      *inlineQuestionSession
	questionTitle string
	questionTask  string

	// reportActive is set when the final report (WithReport) took over the
	// frame after a successful run; the body then shows the report instead
	// of the task list and log pane. reportAvailable records that a non-empty
	// report was rendered: b leaves it, r brings it back (the content is
	// immutable once the run is over, and the viewport keeps its offset).
	reportActive    bool
	reportAvailable bool
	reportViewport  viewport.Model

	lastViewportContent string
	lastViewportTask    string
}

type taskView struct {
	spec   taskSpec
	status taskStatus

	logs []string

	progress     float64
	progressNote string

	startedAt  time.Time
	finishedAt time.Time

	err      error
	canceled bool
}

// mergedLogLine is one output line in the merged log buffer, tagged with the
// task that produced it so provenance survives interleaving.
type mergedLogLine struct {
	taskID string
	line   string
}

func newModel(specs []taskSpec, opts Options, updates <-chan tea.Msg, ctrl *controller) *model {
	tasks := make([]*taskView, len(specs))
	index := make(map[string]*taskView, len(specs))
	for i, spec := range specs {
		tv := &taskView{
			spec:   spec,
			status: taskPending,
		}
		tasks[i] = tv
		index[spec.id] = tv
	}
	m := &model{
		opts:       opts,
		tasks:      tasks,
		taskLookup: index,
		controller: ctrl,
		updates:    updates,
		selected:   0,
		logView:    opts.LogView,
		started:    time.Now(),
	}
	m.viewport = viewport.New()
	m.reportViewport = viewport.New()
	m.reportViewport.SoftWrap = true
	m.progressBar = progress.New(
		progress.WithColors(lipgloss.Color("#8B5CF6"), lipgloss.Color("#38BDF8")),
		progress.WithoutPercentage(),
	)
	return m
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.listenCmd(), m.tickCmd())
}

func (m *model) tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if wrapped, ok := msg.(listenResultMsg); ok {
		// The tagged message came from the pending listenCmd: that
		// listener has been consumed, so a fresh one may be issued at
		// the end of this Update.
		m.listening = false
		msg = wrapped.inner
	}
	var cmds []tea.Cmd
	questionHandled := false

	if m.question != nil {
		qCmd, consumed := m.question.Update(msg)
		if qCmd != nil {
			cmds = append(cmds, qCmd)
		}
		if consumed {
			if _, isKey := msg.(tea.KeyMsg); isKey {
				questionHandled = true
			}
		}
		if m.question != nil && m.question.isFinished() {
			m.question = nil
			m.questionTitle = ""
			m.questionTask = ""
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.adjustLayout()
		m.ready = true
	case tea.KeyPressMsg:
		// Key releases are deliberately ignored: v2 delivers a release
		// alongside every press, and actions must fire once per press.
		if questionHandled {
			break
		}
		if cmd := m.handleKey(msg); cmd != nil {
			cmds = append(cmds, cmd)
		}
	case taskStartedMsg:
		m.onTaskStarted(msg)
	case taskOutputMsg:
		m.onTaskOutput(msg)
	case taskProgressMsg:
		m.onTaskProgress(msg)
	case taskFinishedMsg:
		m.onTaskFinished(msg)
	case scheduleDiagnosticsMsg:
		if task := m.taskLookup[msg.TaskID]; task != nil {
			line := "[scheduler] " + msg.Message
			task.appendLog(line, m.opts.LogCapacity)
			m.appendMergedLog(msg.TaskID, line)
		}
	case executorFinishedMsg:
		m.updatesClosed = true
		if m.activateReport() {
			// The report takes over the frame and must stay readable:
			// keep the UI open for the exit key even with AutoExit on.
			m.waitingForExit = true
		} else {
			m.waitingForExit = !m.opts.AutoExit
			if m.opts.AutoExit {
				cmds = append(cmds, tea.Quit)
			}
		}
	case executorErroredMsg:
		m.updatesClosed = true
		m.waitingForExit = !m.opts.AutoExit
		if m.opts.AutoExit {
			cmds = append(cmds, tea.Quit)
		}
	case tickMsg:
		// Periodic redraw keeps spinners, elapsed time, and progress
		// fresh between controller events; state updates below.
	case questionStartedMsg:
		m.question = msg.Session
		m.questionTitle = msg.Title
		m.questionTask = msg.TaskID
		if m.question != nil {
			if m.viewport.Width() > 0 {
				m.question.SetWidth(m.viewport.Width())
			}
			if cmd := m.question.Init(); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
	case questionFinishedMsg:
		if m.question != nil && m.question.TaskID() == msg.TaskID {
			m.question = nil
		}
		m.questionTitle = ""
		m.questionTask = ""
	}

	if m.ready {
		m.refreshViewport()
		m.updateSummary()
	}

	if m.updatesClosed {
		return m, tea.Batch(cmds...)
	}
	cmds = append(cmds, m.listenCmd(), m.tickCmd())
	return m, tea.Batch(cmds...)
}

func (m *model) handleKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "q", "esc":
		if m.controller != nil {
			m.controller.Cancel()
		}
		return tea.Quit
	case "ctrl+c":
		if m.controller != nil {
			m.controller.Cancel()
		}
		return tea.Quit
	case "up", "k":
		if m.reportActive {
			m.reportViewport.ScrollUp(1)
			break
		}
		if len(m.tasks) == 0 {
			return nil
		}
		if m.selected > 0 {
			m.selected--
		}
		m.pinned = true
	case "down", "j":
		if m.reportActive {
			m.reportViewport.ScrollDown(1)
			break
		}
		if len(m.tasks) == 0 {
			return nil
		}
		if m.selected < len(m.tasks)-1 {
			m.selected++
		}
		m.pinned = true
	case "f":
		if m.reportActive {
			break
		}
		m.pinned = false
		if m.lastActive != "" {
			m.selected = m.indexOfTask(m.lastActive)
		}
	case "g":
		if m.reportActive {
			m.reportViewport.GotoTop()
			break
		}
		m.viewport.GotoTop()
	case "G":
		if m.reportActive {
			m.reportViewport.GotoBottom()
			break
		}
		m.viewport.GotoBottom()
	case " ", "space", "pgdown":
		if m.reportActive {
			m.reportViewport.PageDown()
		}
	case "pgup":
		if m.reportActive {
			m.reportViewport.PageUp()
		}
	case "b", "h", "left":
		// Deactivate the report and return to the task view, keeping the
		// run's final state (task list, per-step logs, statuses).
		if m.reportActive {
			m.reportActive = false
		}
	case "r":
		// Bring the report back after going back to the task view. The
		// run is over, so the cached content is final; the viewport keeps
		// its scroll position.
		if !m.reportActive && m.reportAvailable {
			m.reportActive = true
			if m.width > 0 && m.height > 0 {
				m.sizeReportViewport()
			}
		}
	case "l":
		if m.reportActive {
			break
		}
		if m.logView == MergedLogs {
			m.logView = PerStepLogs
		} else {
			m.logView = MergedLogs
		}
		// Force the log pane to re-render in the new mode.
		m.lastViewportContent = ""
		m.lastViewportTask = ""
	case "enter", "ctrl+j":
		if m.waitingForExit {
			if m.controller != nil {
				m.controller.Cancel()
			}
			return tea.Quit
		}
		m.pinned = true
	}
	return nil
}

func (m *model) onTaskStarted(msg taskStartedMsg) {
	task := m.taskLookup[msg.ID]
	if task == nil {
		return
	}
	task.status = taskRunning
	task.startedAt = msg.At
	task.progress = 0
	task.progressNote = ""
	m.followTask(msg.ID)
}

func (m *model) onTaskOutput(msg taskOutputMsg) {
	task := m.taskLookup[msg.ID]
	if task == nil {
		return
	}
	task.appendLog(msg.Line, m.opts.LogCapacity)
	m.appendMergedLog(msg.ID, msg.Line)
	m.followTask(msg.ID)
}

func (m *model) onTaskProgress(msg taskProgressMsg) {
	task := m.taskLookup[msg.ID]
	if task == nil {
		return
	}
	task.progress = clamp01(msg.Percent)
	task.progressNote = msg.Note
	m.followTask(msg.ID)
}

func (m *model) onTaskFinished(msg taskFinishedMsg) {
	task := m.taskLookup[msg.ID]
	if task == nil {
		return
	}
	task.finishedAt = msg.At
	task.err = msg.Err
	task.canceled = msg.Canceled
	if msg.Canceled {
		task.status = taskCanceled
		task.progress = 1
		if task.progressNote == "" {
			task.progressNote = "canceled"
		}
	} else if msg.Err != nil {
		task.status = taskFailed
		task.progress = 1
		if msg.Err != nil {
			task.progressNote = msg.Err.Error()
		}
	} else {
		task.status = taskSuccess
		task.progress = 1
		if task.progressNote == "" {
			task.progressNote = "completed"
		}
	}
	m.followTask(msg.ID)
}

func (m *model) followTask(id string) {
	m.lastActive = id
	if m.pinned {
		return
	}
	m.selected = m.indexOfTask(id)
}

func (m *model) View() tea.View {
	if !m.ready {
		return tea.NewView("starting up…")
	}

	if m.reportActive {
		return m.viewReport()
	}

	m.adjustLayout()

	bodyHeight := m.bodyHeight()
	listWidth := m.listWidth()
	paneHeight := m.viewport.Height() + m.viewportExtraHeight()
	if paneHeight > bodyHeight {
		paneHeight = bodyHeight
	}
	if paneHeight < 3 {
		paneHeight = 3
	}
	viewportPane := m.opts.Theme.Panes.Viewport.
		Width(m.viewport.Width()).
		Height(paneHeight).
		Render(m.viewportContent())

	questionContent := m.renderQuestion()
	var questionPane string
	if questionContent != "" {
		questionPane = m.opts.Theme.Panes.Viewport.
			Width(m.viewport.Width()).
			Render(questionContent)
	}

	rightColumn := viewportPane
	if questionPane != "" {
		rightColumn = lipgloss.JoinVertical(lipgloss.Left, rightColumn, questionPane)
	}

	rightHeight := lipgloss.Height(rightColumn)
	if rightHeight < 1 {
		rightHeight = 1
	}

	listStyle := m.opts.Theme.Panes.List.Width(listWidth)
	listInner := listWidth - 4 // border + horizontal padding of the list pane
	if listInner < 1 {
		listInner = 1
	}
	listContent := m.renderTaskList(listInner)
	frameHeight := lipgloss.Height(listStyle.Render("x")) - lipgloss.Height("x")
	if frameHeight < 0 {
		frameHeight = 0
	}
	contentHeight := rightHeight - frameHeight
	if contentHeight < 0 {
		contentHeight = 0
	}
	listBody := lipgloss.NewStyle().
		Width(listInner).
		Height(contentHeight).
		AlignVertical(lipgloss.Top).
		Render(listContent)
	listPane := listStyle.Render(listBody)

	divider := m.renderDivider(rightHeight)

	row := lipgloss.JoinHorizontal(
		lipgloss.Top,
		listPane,
		divider,
		rightColumn,
	)

	sections := make([]string, 0, 4)
	if header := m.renderHeader(); header != "" {
		sections = append(sections, header)
	}
	sections = append(sections, row)
	if footer := m.renderFooter(); footer != "" {
		sections = append(sections, footer)
	}
	if prompt := m.renderExitPrompt(); prompt != "" {
		sections = append(sections, prompt)
	}
	view := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, sections...) + "\n")
	view.AltScreen = m.opts.UseAltScreen
	return view
}

func (m *model) adjustLayout() {
	if m.width <= 0 || m.height <= 0 {
		return
	}

	body := m.bodyHeight()
	m.viewport.SetWidth(m.computeViewportWidth())
	if m.question != nil {
		m.question.SetWidth(m.viewport.Width())
	}

	questionHeight := 0
	if questionContent := m.renderQuestion(); questionContent != "" {
		questionPane := m.opts.Theme.Panes.Viewport.
			Width(m.viewport.Width()).
			Render(questionContent)
		questionHeight = lipgloss.Height(questionPane)
	}

	extraHeight := m.viewportExtraHeight()
	logHeight := body - questionHeight - extraHeight
	if logHeight < 3 {
		logHeight = 3
	}
	maxLogHeight := body - questionHeight
	if maxLogHeight < 1 {
		maxLogHeight = 1
	}
	if logHeight > maxLogHeight {
		logHeight = maxLogHeight
	}
	if logHeight < 1 {
		logHeight = 1
	}
	m.viewport.SetHeight(logHeight)

	barWidth := m.viewport.Width() - 4
	if barWidth < 10 {
		barWidth = m.viewport.Width() - 2
	}
	if barWidth < 1 {
		barWidth = 1
	}
	m.progressBar.SetWidth(barWidth)

	if m.reportActive {
		m.sizeReportViewport()
	}
}

func (m *model) viewportExtraHeight() int {
	extra := 0
	if progressPane := m.renderProgressPane(); progressPane != "" {
		extra += lipgloss.Height(progressPane)
	}
	return extra
}

func (m *model) renderQuestion() string {
	if m.question == nil {
		return ""
	}
	content := m.renderActiveQuestion()
	if content == "" {
		return ""
	}
	return content
}

func (m *model) renderActiveQuestion() string {
	view := ""
	if m.question != nil {
		view = strings.TrimRight(m.question.View(), "\n")
	}
	if strings.TrimSpace(view) == "" && strings.TrimSpace(m.questionTitle) == "" {
		return ""
	}

	var segments []string
	if title := strings.TrimSpace(m.questionTitle); title != "" {
		segments = append(segments, m.opts.Theme.Question.Title.Render("Question: "+title))
	}
	if strings.TrimSpace(view) != "" {
		bodyStyle := m.opts.Theme.Question.Body
		segments = append(segments, bodyStyle.Render(view))
	}
	if len(segments) == 0 {
		return ""
	}
	return lipgloss.JoinVertical(lipgloss.Left, segments...)
}

func (m *model) viewportContent() string {
	logs := lipgloss.NewStyle().Width(m.viewport.Width()).Height(m.viewport.Height()).Render(m.viewport.View())
	if progressPane := m.renderProgressPane(); progressPane != "" {
		return lipgloss.JoinVertical(lipgloss.Left, logs, progressPane)
	}
	return logs
}

func (m *model) renderFooter() string {
	if m.footerView == "" {
		return ""
	}
	if m.width > 0 {
		return lipgloss.PlaceHorizontal(m.width, lipgloss.Left, m.footerView)
	}
	return m.footerView
}

func (m *model) renderExitPrompt() string {
	if !m.waitingForExit {
		return ""
	}
	// When the run finished with a report on screen that the user went back
	// from, point at the reopen key: this prompt only shows once the run is
	// over, which is exactly when r applies.
	msg := "↩ run finished — press Enter or Ctrl+C to exit"
	if m.reportAvailable && !m.reportActive {
		msg = "↩ run finished — press Enter to exit, r to reopen the report"
	}
	rendered := lipgloss.NewStyle().Faint(true).Padding(0, 1).Render(msg)
	if m.width > 0 {
		return lipgloss.PlaceHorizontal(m.width, lipgloss.Left, rendered)
	}
	return rendered
}

// activateReport renders the registered final report (WithReport), if any.
// A non-empty report takes over the TUI frame; the caller must keep the UI
// open so the report can be read. It reports whether the report is on screen.
func (m *model) activateReport() bool {
	if m.opts.Report == nil {
		return false
	}
	content := strings.TrimRight(m.renderReport(), "\n")
	if strings.TrimSpace(content) == "" {
		return false
	}
	m.reportActive = true
	m.reportAvailable = true
	m.reportViewport.SetContent(m.styledReportContent(content))
	if m.width > 0 && m.height > 0 {
		m.sizeReportViewport()
	}
	return true
}

// renderReport calls the user's renderer with a results snapshot. A panic in
// the renderer is treated as "no report" so a broken renderer can never take
// the UI down with it.
func (m *model) renderReport() (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = ""
		}
	}()
	var results TaskResult
	if m.controller != nil {
		results = m.controller.Results()
	}
	return m.opts.Report(results)
}

// styledReportContent applies the same per-line rule as the log pane: lines
// that already carry ANSI styling pass through untouched, plain lines get the
// theme's log style.
func (m *model) styledReportContent(content string) string {
	lines := strings.Split(content, "\n")
	styled := make([]string, len(lines))
	for i, line := range lines {
		if strings.ContainsRune(line, '\x1b') {
			styled[i] = line
		} else {
			styled[i] = m.opts.Theme.Log.Render(line)
		}
	}
	return strings.Join(styled, "\n")
}

// sizeReportViewport fits the report viewport to the rendered text: the full
// window width (edge to edge — the report renders without pane chrome), and
// only as tall as the content needs. Long reports are capped at the body
// area, which is what the scroll and page keys navigate; short reports leave
// the rest of the frame blank instead of padding with empty lines.
func (m *model) sizeReportViewport() {
	width := m.width
	if width < 1 {
		width = 1
	}
	m.reportViewport.SetWidth(width)

	// TotalLineCount accounts for soft wrap at the width just set, so the
	// viewport never renders blank padding below the report.
	height := m.reportViewport.TotalLineCount()
	if body := m.bodyHeight(); height > body {
		height = body
	}
	if height < 1 {
		height = 1
	}
	m.reportViewport.SetHeight(height)
}

// viewReport renders the final report taking over the frame: header, the
// report content, the slim report footer (no progress bar), and the exit
// prompt. The report renders edge to edge with no pane chrome: the renderer
// shapes its own layout and pipestep adds none of its own.
func (m *model) viewReport() tea.View {
	m.adjustLayout()

	sections := make([]string, 0, 4)
	if header := m.renderHeader(); header != "" {
		sections = append(sections, header)
	}
	sections = append(sections, m.reportViewport.View())
	if footer := m.renderFooter(); footer != "" {
		sections = append(sections, footer)
	}
	if prompt := m.renderExitPrompt(); prompt != "" {
		sections = append(sections, prompt)
	}
	view := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, sections...) + "\n")
	view.AltScreen = m.opts.UseAltScreen
	return view
}

func (m *model) renderDivider(height int) string {
	if height < 1 {
		height = 1
	}
	glyph := m.opts.Theme.Panes.Divider.Render("|")
	if lipgloss.Width(glyph) == 0 {
		glyph = "|"
	}
	lines := make([]string, height)
	for i := range lines {
		lines[i] = glyph
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m *model) listWidth() int {
	if m.width == 0 {
		return 32
	}
	divider := m.dividerWidth()
	borderAllowance := 4
	minViewport := 20

	width := m.width / 3
	if width < 18 {
		width = 18
	}
	if width > 46 {
		width = 46
	}

	maxWidth := max(m.width-(minViewport+borderAllowance+divider), 12)
	if width > maxWidth {
		width = maxWidth
	}
	if width < 12 {
		width = 12
	}
	return width
}

func (m *model) computeViewportWidth() int {
	if m.width == 0 {
		return 60
	}
	listContent := m.listWidth()
	borderAllowance := 4
	divider := m.dividerWidth()
	available := max(m.width-listContent-borderAllowance-divider, 28)
	return available
}

func (m *model) dividerWidth() int {
	glyph := m.opts.Theme.Panes.Divider.Render("|")
	width := lipgloss.Width(glyph)
	if width == 0 {
		return 1
	}
	return width
}

func (m *model) bodyHeight() int {
	height := m.height
	if height <= 0 {
		return 0
	}
	// The header row renders when a title is set or tasks exist.
	if strings.TrimSpace(m.opts.Title) != "" || len(m.tasks) > 0 {
		height--
	}
	height -= m.footerHeight
	if m.waitingForExit {
		height--
	}
	if m.opts.MaxHeight > 0 && height > m.opts.MaxHeight {
		height = m.opts.MaxHeight
	}
	if height < 5 {
		height = 5
	}
	return height
}

func (m *model) refreshViewport() {
	if len(m.tasks) == 0 {
		if m.lastViewportContent != "" || m.lastViewportTask != "" {
			m.viewport.SetContent("")
			m.lastViewportContent = ""
			m.lastViewportTask = ""
		}
		return
	}
	if m.selected < 0 || m.selected >= len(m.tasks) {
		m.selected = 0
	}
	var content string
	if m.logView == MergedLogs {
		content = m.styledMergedLogContent()
	} else {
		content = m.styledLogContent(m.tasks[m.selected])
	}
	if content == m.lastViewportContent && m.lastViewportTask == m.viewportOwnerID() {
		return
	}
	m.viewport.SetContent(content)
	m.viewport.GotoBottom()
	m.lastViewportContent = content
	m.lastViewportTask = m.viewportOwnerID()
}

// viewportOwnerID identifies the content source of the log pane so refresh
// can skip re-rendering unchanged content: the selected task in per-step
// mode, or a fixed marker in merged mode.
func (m *model) viewportOwnerID() string {
	if m.logView == MergedLogs {
		return "\x00merged"
	}
	if m.selected < 0 || m.selected >= len(m.tasks) {
		return ""
	}
	return m.tasks[m.selected].spec.id
}

// styledMergedLogContent renders the whole run's output in arrival order,
// each line prefixed with its step id (matching the console runner's
// "[stepid] line" format) so provenance stays clear when lines interleave.
func (m *model) styledMergedLogContent() string {
	if len(m.mergedLogs) == 0 {
		return ""
	}
	lines := make([]string, len(m.mergedLogs))
	for i, entry := range m.mergedLogs {
		prefixed := fmt.Sprintf("[%s] %s", entry.taskID, entry.line)
		if strings.ContainsRune(entry.line, '\x1b') {
			// Already carries the writer's ANSI styling: pass through
			// untouched, like the per-step pane does.
			lines[i] = prefixed
		} else {
			lines[i] = m.opts.Theme.Log.Render(prefixed)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *model) styledLogContent(task *taskView) string {
	if len(task.logs) == 0 {
		return ""
	}
	lines := make([]string, len(task.logs))
	for i, line := range task.logs {
		if strings.ContainsRune(line, '\x1b') {
			// Captured console output already carries the writer's ANSI
			// styling. Re-styling it would nest escape sequences inside the
			// sliding viewport, which tears frames in some terminals; pass
			// those lines through untouched instead.
			lines[i] = line
		} else {
			lines[i] = m.opts.Theme.Log.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderTaskList(width int) string {
	if len(m.tasks) == 0 {
		empty := m.opts.Theme.HeaderHint.Render("no tasks")
		return lipgloss.NewStyle().Width(width).Render(empty)
	}
	lines := make([]string, 0, len(m.tasks))
	for idx, task := range m.tasks {
		active := idx == m.selected
		line := m.renderTaskLine(task, active, width)
		lines = append(lines, line)
	}
	content := strings.Join(lines, "\n")
	return lipgloss.NewStyle().
		Width(width).
		Render(content)
}

func (m *model) renderProgressPane() string {
	if len(m.tasks) == 0 {
		return m.progressBar.ViewAs(0)
	}
	if m.selected < 0 || m.selected >= len(m.tasks) {
		return m.progressBar.ViewAs(0)
	}
	task := m.tasks[m.selected]
	percent := task.progress
	if task.status == taskSuccess || task.status == taskFailed || task.status == taskCanceled {
		percent = 1
	}
	percent = clamp01(percent)
	bar := m.progressBar.ViewAs(percent)

	viewWidth := m.viewport.Width()
	title := task.spec.title
	if title == "" {
		title = task.spec.id
	}
	label := m.opts.Theme.TaskMeta.Render(title)
	if note := strings.TrimSpace(task.progressNote); note != "" && task.status == taskRunning {
		label += m.opts.Theme.TaskMeta.Render(" · " + note)
	}
	pct := m.opts.Theme.TaskMeta.Render(fmt.Sprintf("%3.0f%%", percent*100))
	line := label
	if gap := viewWidth - lipgloss.Width(line) - lipgloss.Width(pct); gap >= 1 {
		line += strings.Repeat(" ", gap) + pct
	}
	return lipgloss.NewStyle().Width(viewWidth).Render(
		lipgloss.JoinVertical(lipgloss.Left, line, bar),
	)
}

func (m *model) renderTaskLine(task *taskView, active bool, width int) string {
	statusStyle, ok := m.opts.Theme.TaskStatus[task.status]
	if !ok {
		statusStyle = lipgloss.NewStyle()
	}
	waitingForInput := m.question != nil && m.questionTask != "" && m.questionTask == task.spec.id
	icon := statusIcon(task.status)
	if task.status == taskRunning {
		icon = m.spinnerFrame()
	}
	if waitingForInput {
		icon = "?"
	}

	titleColor := statusTitleColor(task.status)
	if fg := statusStyle.GetForeground(); fg != nil {
		titleColor = fg
	}
	if waitingForInput {
		titleColor = lipgloss.Color("#fb923c")
	}

	cursorStyle := lipgloss.NewStyle().Width(2).Align(lipgloss.Center)
	cursor := cursorStyle.Render(" ")
	if active {
		cursorStyle = cursorStyle.Foreground(titleColor).Bold(true)
		cursor = cursorStyle.Render("›")
	}

	markerStyle := lipgloss.NewStyle().Width(2).Align(lipgloss.Center).Foreground(titleColor)
	if active || task.status == taskRunning || waitingForInput {
		markerStyle = markerStyle.Bold(true)
	}
	marker := markerStyle.Render(icon)

	title := task.spec.title
	if title == "" {
		title = task.spec.id
	}
	metaSeg := ""
	if metaText := m.taskMetaText(task); metaText != "" {
		metaStyle := m.opts.Theme.TaskMeta
		if active {
			metaStyle = metaStyle.Bold(true)
		}
		metaSeg = metaStyle.Render(metaText)
	}

	titleAvail := width - 8
	if titleAvail < 4 {
		titleAvail = 4
	}
	if metaSeg != "" {
		titleAvail -= lipgloss.Width(metaSeg) + 1
		if titleAvail < 4 {
			titleAvail = 4
		}
	}
	titleStyle := lipgloss.NewStyle().Foreground(titleColor)
	if active {
		titleStyle = titleStyle.Bold(true)
	}
	titleSeg := titleStyle.Render(truncateText(title, titleAvail))

	line := cursor + marker + " " + titleSeg
	if metaSeg != "" {
		gap := width - lipgloss.Width(cursor) - lipgloss.Width(marker) - 1 -
			lipgloss.Width(titleSeg) - lipgloss.Width(metaSeg) - 1
		if gap < 1 {
			gap = 1
		}
		line += strings.Repeat(" ", gap) + metaSeg
	}

	return lipgloss.NewStyle().Width(width).Render(line)
}

// taskMetaText renders the right-aligned column for a task row:
// percentage while running, duration once finished.
func (m *model) taskMetaText(task *taskView) string {
	switch task.status {
	case taskRunning:
		if task.progress > 0 {
			return fmt.Sprintf("%.0f%%", task.progress*100)
		}
		if !task.startedAt.IsZero() {
			return time.Since(task.startedAt).Round(time.Second).String()
		}
	case taskSuccess, taskFailed, taskCanceled:
		if !task.finishedAt.IsZero() && !task.startedAt.IsZero() {
			return task.finishedAt.Sub(task.startedAt).Round(time.Millisecond).String()
		}
	}
	return ""
}

func (m *model) renderHeader() string {
	title := strings.TrimSpace(m.opts.Title)
	meta := m.renderHeaderMeta()
	if title == "" && meta == "" {
		return ""
	}
	left := ""
	if title != "" {
		left = m.opts.Theme.AppTitle.Render(title)
	}
	line := left
	switch {
	case left != "" && meta != "" && m.width > 0:
		gap := m.width - lipgloss.Width(left) - lipgloss.Width(meta)
		if gap < 1 {
			gap = 1
		}
		line = left + strings.Repeat(" ", gap) + meta
	case left != "" && meta != "":
		line = left + "  " + meta
	default:
		line = left + meta
	}
	if m.width > 0 {
		line = lipgloss.NewStyle().Width(m.width).Render(line)
	}
	return line
}

func (m *model) renderHeaderMeta() string {
	if len(m.tasks) == 0 {
		return ""
	}
	var completed, failed, running, waiting int
	for _, task := range m.tasks {
		switch task.status {
		case taskSuccess:
			completed++
		case taskFailed:
			failed++
		case taskRunning:
			running++
		default:
			waiting++
		}
	}
	sep := m.opts.Theme.HeaderHint.Render("·")
	segments := []string{
		m.statusSegment(taskSuccess, completed),
		m.statusSegment(taskFailed, failed),
		m.statusSegment(taskRunning, running),
		m.statusSegment(taskPending, waiting),
		// No clock glyph: U+23F1 is emoji-eligible and some terminals draw
		// it as a color alarm clock, overriding the theme. Plain text only.
		m.opts.Theme.HeaderHint.Render(time.Since(m.started).Round(time.Second).String()),
	}
	return strings.Join(segments, " "+sep+" ")
}

func (m *model) statusSegment(status taskStatus, count int) string {
	style, ok := m.opts.Theme.TaskStatus[status]
	if !ok {
		style = lipgloss.NewStyle().Foreground(statusTitleColor(status))
	}
	return style.Render(fmt.Sprintf("%s%d", statusIcon(status), count))
}

func (m *model) defaultStatusBarContent() string {
	var done, canceled int
	for _, task := range m.tasks {
		switch task.status {
		case taskSuccess, taskFailed:
			done++
		case taskCanceled:
			done++
			canceled++
		}
	}
	total := m.summary.Total
	frac := 0.0
	if total > 0 {
		frac = clamp01(float64(done) / float64(total))
	}
	// The status bar style adds horizontal padding, so lay content out
	// within width-2 to avoid overflowing the window.
	avail := m.width
	if avail > 2 {
		avail -= 2
	}
	barWidth := 24
	if m.width > 0 {
		barWidth = min(24, max(avail-44, 8))
	}
	filled := int(frac*float64(barWidth) + 0.5)
	filledColor := lipgloss.Color("#22c55e")
	switch {
	case m.summary.Failed > 0:
		filledColor = lipgloss.Color("#ef4444")
	case canceled > 0:
		filledColor = lipgloss.Color("#f97316")
	}
	bar := lipgloss.NewStyle().Foreground(filledColor).Render(strings.Repeat("▰", filled)) +
		lipgloss.NewStyle().Foreground(lipgloss.Color("#334155")).Render(strings.Repeat("▱", barWidth-filled))
	label := m.opts.Theme.HeaderHint.Render(fmt.Sprintf("%d/%d", done, total))
	left := bar + " " + label
	logMode := "merged"
	if m.logView == PerStepLogs {
		logMode = "per-step"
	}
	hintText := fmt.Sprintf("↑/↓ select · g/G scroll · f follow · l logs: %s · q quit", logMode)
	hint := m.opts.Theme.HeaderHint.Render(hintText)
	if m.width > 0 {
		if gap := avail - lipgloss.Width(left) - lipgloss.Width(hint) - 1; gap >= 1 {
			left += strings.Repeat(" ", gap) + hint
		}
	}
	return left
}

// reportFooterContent is the task-view-free footer shown while the final
// report is on screen: navigation hints only, no progress bar or run counts.
func (m *model) reportFooterContent() string {
	return m.opts.Theme.HeaderHint.Render("↑/↓ scroll · space/PgDn/PgUp page · g/G top/bottom · b back · q quit")
}

func (m *model) indexOfTask(id string) int {
	for idx, task := range m.tasks {
		if task.spec.id == id {
			return idx
		}
	}
	return m.selected
}

// listenResultMsg tags a message delivered by listenCmd so Update can tell
// that the pending listener has been consumed and may be replaced.
type listenResultMsg struct{ inner tea.Msg }

func (m *model) listenCmd() tea.Cmd {
	if m.updatesClosed || m.listening {
		return nil
	}
	m.listening = true
	return func() tea.Msg {
		msg, ok := <-m.updates
		if !ok {
			return executorFinishedMsg{}
		}
		return listenResultMsg{inner: msg}
	}
}

func (m *model) updateSummary() {
	var completed, failed, running int
	for _, task := range m.tasks {
		switch task.status {
		case taskSuccess:
			completed++
		case taskFailed:
			failed++
		case taskRunning:
			running++
		case taskPending:
		case taskReady:
		case taskCanceled:
		}
	}
	m.summary = RunSummary{
		Completed: completed,
		Failed:    failed,
		Running:   running,
		Total:     len(m.tasks),
		Elapsed:   time.Since(m.started),
	}

	// The finished report gets a slim footer: the progress bar and run counts
	// belong to the task view; the header meta carries them here. A custom
	// status bar yields to the report footer for the same reason.
	switch {
	case m.reportActive:
		m.footerView = m.opts.Theme.StatusBar.Render(m.reportFooterContent())
	case m.opts.StatusBar != nil:
		m.footerView = m.opts.Theme.StatusBar.Render(m.opts.StatusBar(m.summary))
	default:
		m.footerView = m.opts.Theme.StatusBar.Render(m.defaultStatusBarContent())
	}
	m.footerHeight = lipgloss.Height(m.footerView)

	if m.ready {
		m.adjustLayout()
	}
}

func (task *taskView) appendLog(line string, limit int) {
	task.logs = append(task.logs, line)
	if limit > 0 && len(task.logs) > limit {
		task.logs = task.logs[len(task.logs)-limit:]
	}
}

// appendMergedLog records one line in the merged log buffer, applying the
// same retention limit as the per-task buffers.
func (m *model) appendMergedLog(taskID, line string) {
	m.mergedLogs = append(m.mergedLogs, mergedLogLine{taskID: taskID, line: line})
	if limit := m.opts.LogCapacity; limit > 0 && len(m.mergedLogs) > limit {
		m.mergedLogs = m.mergedLogs[len(m.mergedLogs)-limit:]
	}
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *model) spinnerFrame() string {
	return spinnerFrames[int(time.Since(m.started).Milliseconds()/100)%len(spinnerFrames)]
}

func truncateText(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func statusIcon(status taskStatus) string {
	switch status {
	case taskPending:
		return "○"
	case taskReady:
		return "◇"
	case taskRunning:
		return "●"
	case taskSuccess:
		return "✓"
	case taskFailed:
		return "✗"
	case taskCanceled:
		return "⊘"
	default:
		return "?"
	}
}

func statusTitleColor(status taskStatus) color.Color {
	switch status {
	case taskPending:
		return lipgloss.Color("#64748b")
	case taskReady:
		return lipgloss.Color("#eab308")
	case taskRunning:
		return lipgloss.Color("#a855f7")
	case taskSuccess:
		return lipgloss.Color("#22c55e")
	case taskFailed:
		return lipgloss.Color("#ef4444")
	case taskCanceled:
		return lipgloss.Color("#f97316")
	default:
		return lipgloss.Color("#e2e8f0")
	}
}
