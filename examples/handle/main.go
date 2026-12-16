// Command handle demonstrates the Start/Handle API: plan validation before
// any work, execution with a handle, a best-effort event tap, and typed
// results read after the run.
//
// It runs in console mode so it works everywhere; flip WithTUI(false) to
// WithTUI(true) on your machine to watch the full Bubble Tea UI.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	clui "github.com/clui/clui"
)

var (
	rawKey       = clui.NewKey[string]("data.raw")
	processedKey = clui.NewKey[string]("data.processed")
	publishedKey = clui.NewKey[bool]("data.published")
)

func main() {
	ctx := context.Background()

	pipeline := clui.NewPipeline()
	pipeline.Step("fetch", fetch,
		clui.StepTitle("Fetch data"),
		clui.StepProvidesKeys(rawKey),
	)
	pipeline.Step("process", process,
		clui.StepTitle("Process data"),
		clui.StepNeedsKeys(rawKey),
		clui.StepProvidesKeys(processedKey),
		clui.StepTimeout(2*time.Second),
	)
	pipeline.Step("publish", publish,
		clui.StepTitle("Publish results"),
		clui.StepNeedsKeys(processedKey),
		clui.StepProvidesKeys(publishedKey),
	)

	// 1. Plan first: wiring mistakes (typos, cycles, duplicates) fail here
	//    with a readable error instead of hanging at runtime.
	plan, err := pipeline.Plan()
	if err != nil {
		log.Fatalf("plan failed: %v", err)
	}
	fmt.Println("Plan:")
	fmt.Println(plan.Render())
	fmt.Println()

	// 2. Start validates again and returns immediately with a handle.
	handle, err := pipeline.Start(ctx,
		clui.WithTitle("Handle Demo"),
		clui.WithTUI(false),
	)
	if err != nil {
		log.Fatalf("start failed: %v", err)
	}

	// 3. Events are a best-effort observability tap — drop-in telemetry,
	//    progress reporting, or debugging. The channel closes when the run
	//    ends.
	go func() {
		for ev := range handle.Events() {
			if finished, ok := ev.(clui.TaskFinished); ok {
				fmt.Printf("[event] task %s finished (err=%v)\n", finished.ID, finished.Err)
			}
		}
	}()

	// 4. Wait for the run, then read typed results out of it.
	if err := handle.Wait(); err != nil {
		var stepErr *clui.StepError
		if errors.As(err, &stepErr) {
			fmt.Printf("step %q failed: %v\n", stepErr.ID, stepErr.Err)
		} else {
			fmt.Printf("run failed: %v\n", err)
		}
	}

	results := handle.Results()
	if raw, ok := rawKey.From(results); ok {
		fmt.Println("raw:      ", raw)
	}
	if processed, ok := processedKey.From(results); ok {
		fmt.Println("processed:", processed)
	}
	if published, ok := publishedKey.From(results); ok {
		fmt.Println("published:", published)
	}

	state := handle.State()
	fmt.Printf("done: %d/%d in %s\n", state.Completed, state.Total, state.Elapsed.Round(time.Millisecond))
}

func fetch(ctx context.Context, step *clui.StepContext) error {
	for i := range 3 {
		step.Progress(float64(i+1)/3.0, "fetching")
		step.Info(fmt.Sprintf("request %d/3", i+1))
		time.Sleep(100 * time.Millisecond)
	}
	rawKey.Set(step, "payload-42")
	return nil
}

func process(ctx context.Context, step *clui.StepContext) error {
	raw := rawKey.MustFromStep(step)
	step.Info("processing " + raw)
	time.Sleep(200 * time.Millisecond)
	processedKey.Set(step, raw+"-processed")
	return nil
}

func publish(ctx context.Context, step *clui.StepContext) error {
	processed := processedKey.MustFromStep(step)
	step.Info("publishing " + processed)
	time.Sleep(100 * time.Millisecond)
	publishedKey.Set(step, true)
	step.Success("published")
	return nil
}
