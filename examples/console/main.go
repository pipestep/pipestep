package main

import (
	"context"
	"fmt"
	"time"

	"github.com/pipestep/pipestep"
)

var (
	consoleFetchKey = pipestep.NewKey[map[string]any]("console.fetch")
	consoleWriteKey = pipestep.NewKey[string]("console.write")
)

func main() {
	ctx := context.Background()
	err := pipestep.Run(ctx, func(p *pipestep.Pipeline) {
		p.Step("fetch", consoleFetch,
			pipestep.StepTitle("Download"),
			pipestep.StepProvides(consoleFetchKey),
		)
		p.Step("write", consoleWrite,
			pipestep.StepTitle("Save"),
			pipestep.StepNeeds(consoleFetchKey),
			pipestep.StepProvides(consoleWriteKey),
		)
	}, pipestep.WithTUI(false), pipestep.WithTitle("Console Mode Demo"))
	if err != nil {
		fmt.Println("error:", err)
	}
}

func consoleFetch(ctx context.Context, step *pipestep.StepContext) error {
	step.Info("fetching API data (simulated)")
	time.Sleep(150 * time.Millisecond)
	consoleFetchKey.Set(step, map[string]any{"status": "ok"})
	step.Success("data fetched")
	return nil
}

func consoleWrite(ctx context.Context, step *pipestep.StepContext) error {
	payload := consoleFetchKey.MustFromStep(step)
	step.InfoJSON("Payload", payload)
	time.Sleep(100 * time.Millisecond)
	step.Success("written to disk")
	consoleWriteKey.Set(step, "done")
	return nil
}
