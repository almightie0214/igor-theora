package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Omission inherits only the registered card with the same id, never another draft.
func (e *Engine) designGoalContext(ctx context.Context, out *strings.Builder, body []byte, prior ...codex.Item) error {
	candidate, _, _, err := graph.ParseGoalSpec(body)
	if err != nil {
		return fmt.Errorf("read related goal candidate: %w", err)
	}
	ids := candidate.RelatedGoals
	if ids == nil {
		registered, err := e.deps.Store.Goal(ctx, candidate.ID)
		if err != nil && !errors.Is(err, store.ErrGoalNotFound) {
			return fmt.Errorf("read related goals for %s: %w", candidate.ID, err)
		}
		ids = registered.RelatedGoals
	}
	fmt.Fprintf(out, "Candidate %s; related_goals [%s]\n", candidate.ID, strings.Join(ids, ", "))
	if len(ids) == 0 {
		out.WriteString("없음\n")
	}
	shown := designShownGoalCards(prior)
	for _, id := range ids {
		goal, tasks, edges, err := e.deps.Store.GoalCard(ctx, id)
		if err != nil {
			return fmt.Errorf("read related Goal %s: %w", id, err)
		}
		var block strings.Builder
		writeDesignGoal(&block, goal, tasks, edges, designGoalCardRead(shown, goal, tasks, edges))
		if designPriorContains(prior, block.String()) {
			fmt.Fprintf(out, "\nG-%d %s (%s)\n%s", goal.Seq, goal.ID, goal.Title, designBodyUnchanged)
		} else {
			out.WriteString(block.String())
		}
	}
	return nil
}

func writeDesignGoal(out *strings.Builder, goal graph.Goal, tasks []graph.Task, edges []graph.Edge, bodyRead bool) {
	ref := "없음"
	if goal.Design != "" {
		ref = "있음 (theora goal show " + goal.ID + "로 현재 등록본 확인)"
	}
	spec := goal.Spec
	if bodyRead {
		spec = strings.TrimSuffix(designBodyUnchanged, "\n")
	}
	fmt.Fprintf(out, "\nG-%d %s (%s); status %s\nsummary: %s\nspec:\n%s\ndesign: %s\n", goal.Seq, goal.ID, goal.Title, graph.GoalStatus(tasks), goal.Summary, spec, ref)
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	for _, task := range tasks {
		fmt.Fprintf(out, "Task %s/%s %s — %s; deps [%s]\n", goal.ID, task.ID, task.Status, task.Title, strings.Join(designTaskDeps(task, edges), ", "))
		if task.BlockedReason != "" {
			fmt.Fprintf(out, "blocked_reason: %s\n", task.BlockedReason)
		}
		spec := task.Spec
		if bodyRead {
			spec = strings.TrimSuffix(designBodyUnchanged, "\n")
		}
		fmt.Fprintf(out, "spec:\n%s\n", spec)
	}
}

// Compare complete JSON lines: string-value substrings cannot stand in for fields.
// The design line alone may be clipped; the head and entire tasks tail must survive.
func designGoalCardRead(shown []string, goal graph.Goal, tasks []graph.Task, edges []graph.Edge) bool {
	if len(shown) == 0 {
		return false
	}
	card, err := graph.FormatGoalCard(goal, tasks, edges)
	if err != nil {
		return false
	}
	head, _, _ := strings.Cut(card, "\n  \"design\":")
	_, tail, _ := strings.Cut(card, "\n  \"tasks\":")
	head += "\n"
	for _, output := range shown {
		if !strings.HasPrefix(output, head) {
			continue
		}
		_, rest, ok := strings.Cut(output[len(head):], "\n  \"tasks\":")
		if ok && strings.HasPrefix(rest, tail) {
			return true
		}
	}
	return false
}

func designTaskDeps(task graph.Task, edges []graph.Edge) []string {
	var deps []string
	for _, edge := range edges {
		if edge.GoalID == task.GoalID && edge.To == task.ID {
			deps = append(deps, edge.SourceGoal()+"/"+edge.From)
		}
	}
	return deps
}

func (e *Engine) designLiveGoals(ctx context.Context, out *strings.Builder, drafts []store.DesignDraft, heading string, prior []codex.Item) error {
	var candidates []store.DesignDraft
	for _, draft := range drafts {
		if draft.Revision != draft.RegisteredRevision {
			candidates = append(candidates, draft)
		}
	}
	out.WriteString("\n" + heading + " Draft\n")
	out.WriteString(designDrafts(candidates, prior))
	for _, draft := range candidates {
		fmt.Fprintf(out, "\n%s Related goals (%s revision %d)\n", heading, draft.ID, draft.Revision)
		if err := e.designGoalContext(ctx, out, draft.Body, prior...); err != nil {
			return err
		}
	}
	out.WriteString("\n" + heading + " Goals\n")
	return e.designGoals(ctx, out)
}
