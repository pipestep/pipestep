package clui

import (
	"context"
	"strings"
	"testing"
)

func noopStep(_ context.Context, _ *StepContext) error { return nil }

func TestPlanHappyPath(t *testing.T) {
	manifest := NewKey[string]("build.manifest")
	artifact := NewKey[[]byte]("build.artifact")

	p := NewPipeline()
	p.Step("fetch", noopStep, StepProvidesKeys(manifest))
	p.Step("build", noopStep,
		StepNeedsKeys(manifest),
		StepProvidesKeys(artifact),
		StepRetries(2),
	)

	plan, err := p.Plan()
	if err != nil {
		t.Fatalf("Plan error: %v", err)
	}
	if plan.Len() != 2 {
		t.Fatalf("expected 2 steps, got %d", plan.Len())
	}
	if len(plan.Specs()) != 2 {
		t.Fatalf("expected 2 specs, got %d", len(plan.Specs()))
	}

	rendered := plan.Render()
	for _, want := range []string{"fetch", "build", "build.manifest", "build.artifact", "attempts: 2"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected render to contain %q, got:\n%s", want, rendered)
		}
	}
}

func TestPlanDanglingNeedsSuggestsTypo(t *testing.T) {
	manifest := NewKey[string]("build.manifest")

	p := NewPipeline()
	p.Step("fetch", noopStep, StepProvidesKeys(manifest))
	p.Step("build", noopStep, StepNeeds("build.manifes")) // typo

	_, err := p.Plan()
	if err == nil {
		t.Fatal("expected dangling dependency error")
	}
	if !strings.Contains(err.Error(), "build.manifes") {
		t.Fatalf("expected error to name the missing key, got: %v", err)
	}
	if !strings.Contains(err.Error(), `did you mean "build.manifest"`) {
		t.Fatalf("expected did-you-mean suggestion, got: %v", err)
	}
}

func TestPlanDetectsCycle(t *testing.T) {
	aKey := NewKey[string]("cycle.a")
	bKey := NewKey[string]("cycle.b")

	p := NewPipeline()
	p.Step("one", noopStep, StepNeedsKeys(bKey), StepProvidesKeys(aKey))
	p.Step("two", noopStep, StepNeedsKeys(aKey), StepProvidesKeys(bKey))

	_, err := p.Plan()
	if err == nil {
		t.Fatal("expected cycle error")
	}
	if !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("expected cycle message, got: %v", err)
	}
	if !strings.Contains(err.Error(), "one") || !strings.Contains(err.Error(), "two") {
		t.Fatalf("expected cycle path in message, got: %v", err)
	}
}

func TestPlanRejectsDuplicateProducers(t *testing.T) {
	shared := NewKey[string]("shared")

	p := NewPipeline()
	p.Step("a", noopStep, StepProvidesKeys(shared))
	p.Step("b", noopStep, StepProvidesKeys(shared))

	_, err := p.Plan()
	if err == nil {
		t.Fatal("expected duplicate producer error")
	}
	if !strings.Contains(err.Error(), "multiple steps") {
		t.Fatalf("expected duplicate producer message, got: %v", err)
	}
}

func TestPlanRejectsSelfNeed(t *testing.T) {
	selfKey := NewKey[string]("self")

	p := NewPipeline()
	p.Step("loop", noopStep, StepNeedsKeys(selfKey), StepProvidesKeys(selfKey))

	_, err := p.Plan()
	if err == nil {
		t.Fatal("expected self-dependency error")
	}
	if !strings.Contains(err.Error(), "produces itself") {
		t.Fatalf("expected self-dependency message, got: %v", err)
	}
}

func TestPlanRejectsDuplicateIDs(t *testing.T) {
	p := NewPipeline()
	p.Step("same", noopStep)
	p.Step("same", noopStep)

	if _, err := p.Plan(); err == nil {
		t.Fatal("expected duplicate ID error")
	}
}

func TestPlanRejectsMissingRun(t *testing.T) {
	p := NewPipeline()
	p.Add(Step{ID: "no-run"})

	if _, err := p.Plan(); err == nil {
		t.Fatal("expected missing Run error")
	}
}

func TestPlanRejectsEmptyPipeline(t *testing.T) {
	if _, err := NewPipeline().Plan(); err == nil {
		t.Fatal("expected empty pipeline error")
	}
}

func TestDidYouMean(t *testing.T) {
	candidates := []string{"build.manifest", "build.artifact", "deploy.target"}
	if got := didYouMean("build.manifes", candidates); got != "build.manifest" {
		t.Fatalf("expected build.manifest, got %q", got)
	}
	if got := didYouMean("completely-different", candidates); got != "" {
		t.Fatalf("expected no suggestion, got %q", got)
	}
}
