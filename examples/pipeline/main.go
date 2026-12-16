package main

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/pipestep/pipestep"
)

var (
	rawDataKey         = pipestep.NewKey[string]("data.raw")
	processedDataKey   = pipestep.NewKey[string]("data.processed")
	targetKey          = pipestep.NewKey[string]("delivery.target")
	publishApprovalKey = pipestep.NewKey[bool]("publish.approved")
	releaseNotesKey    = pipestep.NewKey[string]("publish.notes")
)

func main() {
	ctx := context.Background()

	// Customize the look-and-feel.
	theme := pipestep.DefaultTheme()
	theme.AppTitle = theme.AppTitle.Foreground(lipgloss.Color("#facc15"))
	theme.StatusBar = theme.StatusBar.Foreground(lipgloss.Color("#111827")).Background(lipgloss.Color("#facc15"))
	theme.Panes.List = theme.Panes.List.BorderForeground(lipgloss.Color("#f97316"))
	theme.Log = theme.Log.Foreground(lipgloss.Color("#f1f5f9"))

	statusBar := func(summary pipestep.RunSummary) string {
		return fmt.Sprintf("Done %d/%d | Active %d | Failed %d | Elapsed %s",
			summary.Completed,
			summary.Total,
			summary.Running,
			summary.Failed,
			summary.Elapsed.Round(time.Second),
		)
	}

	err := pipestep.Run(ctx, configurePipeline,
		pipestep.WithExecutionMode(pipestep.Sequential),
		pipestep.WithLogCapacity(200),
		pipestep.WithTheme(theme),
		pipestep.WithStatusBar(statusBar),
		pipestep.WithReport(buildReport),
		pipestep.WithAutoExit(false),
		pipestep.WithTitle("Demo Pipeline"),
		pipestep.WithTUI(true),
		pipestep.WithMaxHeight(24),
	)
	if err != nil {
		fmt.Println("error:", err)
	}
}

func configurePipeline(p *pipestep.Pipeline) {
	p.Step("fetch", fetchData,
		pipestep.StepTitle("Fetch Data"),
		pipestep.StepProvides(rawDataKey),
	)
	p.Step("process", processData,
		pipestep.StepTitle("Process"),
		pipestep.StepNeeds(rawDataKey),
		pipestep.StepProvides(processedDataKey),
	)
	p.Ask(buildTargetQuestion())
	p.Ask(pipestep.Confirm(
		"confirm-publish",
		"Approval",
		publishApprovalKey,
		"Publish the processed payload now?",
		true,
		pipestep.ConfirmDescription("Skip to keep the results for later."),
	))
	p.Ask(pipestep.Text(
		"release-notes",
		"Release Notes",
		releaseNotesKey,
		"Add a release note (optional)",
		"",
		pipestep.TextPlaceholder("Summarize this run"),
		pipestep.TextCharLimit(120),
	))
	p.Step("publish", publishResults,
		pipestep.StepTitle("Publish"),
		pipestep.StepNeeds(processedDataKey, targetKey, publishApprovalKey, releaseNotesKey),
	)
}

// buildReport renders the final report shown when the pipeline finishes —
// the "pipeline gathers data, the report is the product" shape. It receives a
// snapshot of everything the steps produced; the returned block prints to the
// terminal as-is after the run, so shape its layout (sections, separators,
// colors) here.
func buildReport(results pipestep.TaskResult) string {
	processed, _ := processedDataKey.From(results)
	target, _ := targetKey.From(results)
	approved, _ := publishApprovalKey.From(results)
	notes, _ := releaseNotesKey.From(results)

	approvedText := "no"
	if approved {
		approvedText = "yes"
	}
	if strings.TrimSpace(notes) == "" {
		notes = "(none)"
	}

	return lipgloss.JoinVertical(lipgloss.Left,
		lipgloss.NewStyle().Bold(true).Render("Publish Report"),
		"===============",
		fmt.Sprintf("Payload:   %s", processed),
		fmt.Sprintf("Target:    %s", target),
		fmt.Sprintf("Approved:  %s", approvedText),
		fmt.Sprintf("Notes:     %s", notes),
	)
}

func fetchData(ctx context.Context, step *pipestep.StepContext) error {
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

func processData(ctx context.Context, step *pipestep.StepContext) error {
	raw := rawDataKey.MustFromStep(step)
	step.Info("processing payload " + raw)
	time.Sleep(500 * time.Millisecond)
	processedDataKey.Set(step, raw+"-processed")
	step.Success("payload processed")
	return nil
}

func publishResults(ctx context.Context, step *pipestep.StepContext) error {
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
func buildTargetQuestion() pipestep.QuestionSpec {
	return pipestep.HuhQuestion("select-target", "Select Target", []pipestep.TaskKey{targetKey.TaskKey()},
		func(ctx context.Context, in pipestep.TaskResult) (*huh.Form, func() (pipestep.TaskResult, []string, error), error) {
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
			collector := func() (pipestep.TaskResult, []string, error) {
				result := pipestep.TaskResult{targetKey.TaskKey(): target}
				lines := []string{
					fmt.Sprintf("Answer: %s", target),
				}
				return result, lines, nil
			}
			return form, collector, nil
		})
}
