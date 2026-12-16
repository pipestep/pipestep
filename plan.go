package clui

import (
	"fmt"
	"sort"
	"strings"
)

// Plan is a validated pipeline that is ready to execute. Build one with
// [Pipeline.Plan] before calling [Pipeline.Start]; Start plans implicitly.
type Plan struct {
	specs []TaskSpec
}

// Len reports the number of steps in the plan.
func (pl *Plan) Len() int {
	if pl == nil {
		return 0
	}
	return len(pl.specs)
}

// Specs returns a defensive copy of the validated task specs.
func (pl *Plan) Specs() []TaskSpec {
	if pl == nil {
		return nil
	}
	out := make([]TaskSpec, len(pl.specs))
	copy(out, pl.specs)
	return out
}

// Render returns a human-readable, declaration-ordered view of the pipeline
// with each step's dependencies and execution hints. Handy for --dry-run
// style output and debugging:
//
//  1. Fetch Data (fetch)
//  2. Process (process) — needs: data.raw, provides: data.processed
//  3. Approval (approve) — question
func (pl *Plan) Render() string {
	if pl == nil || len(pl.specs) == 0 {
		return ""
	}
	var b strings.Builder
	for i, spec := range pl.specs {
		title := spec.Title
		if title == "" {
			title = spec.ID
		}
		line := fmt.Sprintf("%2d. %s", i+1, title)
		if spec.Title != "" && spec.Title != spec.ID {
			line += fmt.Sprintf(" (%s)", spec.ID)
		}
		var annotations []string
		if len(spec.Consumes) > 0 {
			annotations = append(annotations, "needs: "+joinTaskKeys(spec.Consumes))
		}
		if len(spec.Produces) > 0 {
			annotations = append(annotations, "provides: "+joinTaskKeys(spec.Produces))
		}
		if spec.MaxAttempts > 1 {
			annotations = append(annotations, fmt.Sprintf("attempts: %d", spec.MaxAttempts))
		}
		if spec.Group != "" {
			annotations = append(annotations, "group: "+spec.Group)
		}
		if spec.Timeout > 0 {
			annotations = append(annotations, "timeout: "+spec.Timeout.String())
		}
		if spec.question != nil {
			annotations = append(annotations, "question")
		}
		if len(annotations) > 0 {
			line += " — " + strings.Join(annotations, ", ")
		}
		b.WriteString(line)
		if i < len(pl.specs)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func joinTaskKeys(keys []TaskKey) string {
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = string(key)
	}
	return strings.Join(parts, ", ")
}

// validatePlan runs every check that would otherwise surface as a hang at
// runtime: duplicate or missing IDs, dangling dependencies, ambiguous
// producers, self-dependencies, and cycles.
func validatePlan(specs []TaskSpec) error {
	if len(specs) == 0 {
		return fmt.Errorf("clui: no steps provided")
	}
	if err := validateSpecs(specs); err != nil {
		return err
	}

	// Map every produced key to the steps that declare it.
	producers := make(map[TaskKey][]string, len(specs))
	for _, spec := range specs {
		for _, key := range spec.Produces {
			producers[key] = append(producers[key], spec.ID)
		}
	}
	known := make([]string, 0, len(producers))
	for key := range producers {
		known = append(known, string(key))
	}
	sort.Strings(known)

	for key, ids := range producers {
		if len(ids) > 1 {
			sorted := append([]string(nil), ids...)
			sort.Strings(sorted)
			return fmt.Errorf("clui: key %q is produced by multiple steps: %s", key, strings.Join(sorted, ", "))
		}
	}

	producedBy := make(map[TaskKey]string, len(producers))
	for key, ids := range producers {
		producedBy[key] = ids[0]
	}

	// Every consumed key must be produced somewhere, and never by the
	// consuming step itself (that would wait forever at runtime).
	for _, spec := range specs {
		for _, key := range spec.Consumes {
			if producedBy[key] == spec.ID {
				return fmt.Errorf("clui: step %q consumes key %q that it produces itself", spec.ID, key)
			}
			if _, ok := producers[key]; !ok {
				msg := fmt.Sprintf("clui: step %q needs key %q, but no step produces it", spec.ID, key)
				if suggestion := didYouMean(string(key), known); suggestion != "" {
					msg += fmt.Sprintf(" (did you mean %q?)", suggestion)
				}
				return fmt.Errorf("%s", msg)
			}
		}
	}

	// Dependency edges: producer step → consuming step. Detect cycles.
	edges := make(map[string][]string, len(specs))
	for _, spec := range specs {
		for _, key := range spec.Consumes {
			from := producedBy[key]
			if from != "" && from != spec.ID {
				edges[from] = append(edges[from], spec.ID)
			}
		}
	}
	if cycle := findCycle(specs, edges); cycle != "" {
		return fmt.Errorf("clui: dependency cycle detected: %s", cycle)
	}
	return nil
}

// findCycle returns a readable cycle path ("a → b → a") or "".
func findCycle(specs []TaskSpec, edges map[string][]string) string {
	const (
		white = 0 // unvisited
		gray  = 1 // on the current DFS path
		black = 2 // fully explored
	)
	color := make(map[string]int, len(specs))
	var path []string

	var visit func(id string) []string
	visit = func(id string) []string {
		color[id] = gray
		path = append(path, id)
		for _, next := range edges[id] {
			switch color[next] {
			case gray:
				// Found a cycle: trim the path to where it started.
				start := 0
				for i, p := range path {
					if p == next {
						start = i
						break
					}
				}
				cycle := append(append([]string(nil), path[start:]...), next)
				return cycle
			case white:
				if cyclic := visit(next); cyclic != nil {
					return cyclic
				}
			}
		}
		path = path[:len(path)-1]
		color[id] = black
		return nil
	}

	for _, spec := range specs {
		if color[spec.ID] == white {
			if cycle := visit(spec.ID); cycle != nil {
				return strings.Join(cycle, " → ")
			}
		}
	}
	return ""
}

// didYouMean returns the closest candidate when it is plausibly a typo of
// target (Levenshtein distance within a size-aware threshold), else "".
func didYouMean(target string, candidates []string) string {
	threshold := 2
	if len(target) > 8 {
		threshold = 3
	}
	best := ""
	bestDistance := threshold + 1
	for _, candidate := range candidates {
		distance := levenshtein(target, candidate)
		if distance < bestDistance {
			best = candidate
			bestDistance = distance
		}
	}
	if bestDistance <= threshold {
		return best
	}
	return ""
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}
