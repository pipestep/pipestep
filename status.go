package pipestep

type taskStatus int

const (
	taskPending taskStatus = iota
	taskReady
	taskRunning
	taskSuccess
	taskFailed
	taskCanceled
)
