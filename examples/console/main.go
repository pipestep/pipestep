package main

import (
	"context"
	"fmt"
	"time"

	"github.com/clui/clui"
)

var (
	consoleFetchKey = clui.NewKey[map[string]any]("console.fetch")
	consoleWriteKey = clui.NewKey[string]("console.write")
)

func main() {
	ctx := context.Background()
	err := clui.Run(ctx, func(p *clui.Pipeline) {
		p.Step("fetch", consoleFetch,
			clui.StepTitle("Download"),
			clui.StepProvides(consoleFetchKey),
		)
		p.Step("write", consoleWrite,
			clui.StepTitle("Save"),
			clui.StepNeeds(consoleFetchKey),
			clui.StepProvides(consoleWriteKey),
		)
	}, clui.WithTUI(false), clui.WithTitle("Console Mode Demo"))
	if err != nil {
		fmt.Println("error:", err)
	}
}

func consoleFetch(ctx context.Context, step *clui.StepContext) error {
	step.Info("fetching API data (simulated)")
	time.Sleep(150 * time.Millisecond)
	consoleFetchKey.Set(step, map[string]any{"status": "ok"})
	step.Success("data fetched")
	return nil
}

func consoleWrite(ctx context.Context, step *clui.StepContext) error {
	payload := consoleFetchKey.MustFromStep(step)
	step.InfoJSON("Payload", payload)
	time.Sleep(100 * time.Millisecond)
	step.Success("written to disk")
	consoleWriteKey.Set(step, "done")
	return nil
}
