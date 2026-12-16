package clui

type taskStatus int

const (
	taskPending taskStatus = iota
	taskReady
	taskRunning
	taskSuccess
	taskFailed
	taskCanceled
)

func (ts taskStatus) String() string {
	switch ts {
	case taskPending:
		return "pending"
	case taskReady:
		return "ready"
	case taskRunning:
		return "running"
	case taskSuccess:
		return "success"
	case taskFailed:
		return "failed"
	case taskCanceled:
		return "canceled"
	default:
		return "unknown"
	}
}
