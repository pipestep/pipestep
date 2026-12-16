package main

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"time"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/clui/clui"
)

var (
	rawDataKey         = clui.NewKey[string]("data.raw")
	processedDataKey   = clui.NewKey[string]("data.processed")
	targetKey          = clui.NewKey[string]("delivery.target")
	publishApprovalKey = clui.NewKey[bool]("publish.approved")
	releaseNotesKey    = clui.NewKey[string]("publish.notes")
)

func main() {
	ctx := context.Background()

	// Supply a custom prompter; real applications might wrap their own prompt lib here.
	customPrompter := clui.NewStdPrompter(os.Stdin, os.Stdout)

	// Customize the look-and-feel.
	theme := clui.DefaultTheme()
	theme.AppTitle = theme.AppTitle.Foreground(lipgloss.Color("#facc15"))
	theme.StatusBar = theme.StatusBar.Foreground(lipgloss.Color("#111827")).Background(lipgloss.Color("#facc15"))
	theme.Panes.List = theme.Panes.List.BorderForeground(lipgloss.Color("#f97316"))
	theme.Log = theme.Log.Foreground(lipgloss.Color("#f1f5f9"))

	statusBar := func(summary clui.RunSummary) string {
		return fmt.Sprintf("Done %d/%d | Active %d | Failed %d | Elapsed %s",
			summary.Completed,
			summary.Total,
			summary.Running,
			summary.Failed,
			summary.Elapsed.Round(time.Second),
		)
	}

	err := clui.Run(ctx, configurePipeline,
		clui.WithExecutionMode(clui.Sequential),
		clui.WithLogCapacity(200),
		clui.WithTheme(theme),
		clui.WithStatusBar(statusBar),
		clui.WithAutoExit(false),
		clui.WithTitle("Demo Pipeline"),
		clui.WithTUI(true),
		clui.WithMaxHeight(24),
		clui.WithPrompter(customPrompter),
		clui.WithConsoleWriter(clui.DefaultConsoleWriter()),
	)
	if err != nil {
		fmt.Println("error:", err)
	}
}

func configurePipeline(p *clui.Pipeline) {
	p.Step("fetch", fetchData,
		clui.StepTitle("Fetch Data"),
		clui.StepProvides(rawDataKey),
	)
	p.Step("process", processData,
		clui.StepTitle("Process"),
		clui.StepNeeds(rawDataKey),
		clui.StepProvides(processedDataKey),
	)
	p.Ask(buildTargetQuestion())
	p.Ask(clui.Confirm(
		"confirm-publish",
		"Approval",
		publishApprovalKey,
		"Publish the processed payload now?",
		true,
		clui.ConfirmDescription("Skip to keep the results for later."),
	))
	p.Ask(clui.Text(
		"release-notes",
		"Release Notes",
		releaseNotesKey,
		"Add a release note (optional)",
		"",
		clui.TextPlaceholder("Summarize this run"),
		clui.TextCharLimit(120),
	))
	p.Step("publish", publishResults,
		clui.StepTitle("Publish"),
		clui.StepNeeds(processedDataKey, targetKey, publishApprovalKey, releaseNotesKey),
	)
}

func fetchData(ctx context.Context, step *clui.StepContext) error {
	for i := range 5 {
		step.Progress(float64(i)/5.0, "fetching")
		step.Info(fmt.Sprintf("request %d/5", i+1))
		time.Sleep(150 * time.Millisecond)
	}
	payload := fmt.Sprintf("payload-%d", rand.Intn(1000))
	step.Success("fetched payload " + payload)
	step.InfoJSON("Payload", map[string]any{"value": payload})
	step.WarnErr("rate limit budget", fmt.Errorf("demo warning"))
	rawDataKey.Set(step, payload)
	return nil
}

func processData(ctx context.Context, step *clui.StepContext) error {
	raw := rawDataKey.MustFromStep(step)
	step.Info("processing payload " + raw)
	time.Sleep(500 * time.Millisecond)
	processedDataKey.Set(step, raw+"-processed")
	step.Success("payload processed")
	return nil
}

func publishResults(ctx context.Context, step *clui.StepContext) error {
	processed := processedDataKey.MustFromStep(step)
	target := targetKey.MustFromStep(step)
	approved := publishApprovalKey.MustFromStep(step)
	if !approved {
		step.Warn("publish skipped by user")
		return nil
	}
	notes := releaseNotesKey.MustFromStep(step)
	step.Info(fmt.Sprintf("ready to publish %s to %s", processed, target))
	time.Sleep(250 * time.Millisecond)
	step.Success("published successfully")
	if strings.TrimSpace(notes) != "" {
		step.Info("release note: " + notes)
	}
	step.InfoJSON("Publish Summary", map[string]any{
		"target":    target,
		"processed": processed,
		"notes":     notes,
	})
	return nil
}

// buildTargetQuestion shows the escape hatch for prompts the short aliases
// don't cover: HuhQuestion hands you a raw huh.Form plus a snapshot of the
// results produced so far.
func buildTargetQuestion() clui.QuestionSpec {
	return clui.HuhQuestion("select-target", "Select Target", []clui.TaskKey{targetKey.TaskKey()},
		func(ctx context.Context, in clui.TaskResult) (*huh.Form, func() (clui.TaskResult, []string, error), error) {
			var target string
			form := huh.NewForm(
				huh.NewGroup(
					huh.NewSelect[string]().
						Title("Where should we publish?").
						Options(
							huh.NewOption("Staging", "staging"),
							huh.NewOption("Production", "production"),
						).
						Value(&target),
				),
			)
			collector := func() (clui.TaskResult, []string, error) {
				result := clui.TaskResult{targetKey.TaskKey(): target}
				lines := []string{
					fmt.Sprintf("Answer: %s", target),
				}
				return result, lines, nil
			}
			return form, collector, nil
		})
}
