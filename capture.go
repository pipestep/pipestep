package pipestep

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sync"
)

var outputCaptureMu sync.Mutex

func captureTaskOutput(run func() (TaskResult, error), forward func(string)) (TaskResult, error) {
	outputCaptureMu.Lock()
	defer outputCaptureMu.Unlock()

	stdout := os.Stdout
	stderr := os.Stderr

	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return run()
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return run()
	}

	os.Stdout = stdoutW
	os.Stderr = stderrW

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		streamLines(stdoutR, forward)
	}()
	go func() {
		defer wg.Done()
		streamLines(stderrR, forward)
	}()

	result, runErr := run()

	_ = stdoutW.Close()
	_ = stderrW.Close()
	wg.Wait()

	os.Stdout = stdout
	os.Stderr = stderr

	_ = stdoutR.Close()
	_ = stderrR.Close()

	return result, runErr
}

func streamLines(r io.Reader, forward func(string)) {
	if forward == nil {
		_, _ = io.Copy(io.Discard, r)
		return
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		forward(scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		forward(fmt.Sprintf("[capture error] %v", err))
	}
}
