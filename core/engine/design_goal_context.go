package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Omission inherits only the registered card with the same id, never another draft.
func (e *Engine) designGoalContext(ctx context.Context, out *strings.Builder, body []byte, prior ...codex.Item) error {
	candidate, _, _, err := graph.ParseDraftGoalSpec(body)
	if err != nil {
		return fmt.Errorf("read related goal candidate: %w", err)
	}
	ids := candidate.RelatedGoals
	if ids == nil && candidate.ID != "" {
		registered, err := e.deps.Store.Goal(ctx, candidate.ID)
		if err != nil && !errors.Is(err, store.ErrGoalNotFound) {
			return fmt.Errorf("read related goals for %s: %w", candidate.ID, err)
		}
		ids = registered.RelatedGoals
	}
	fmt.Fprintf(out, "Candidate %s; related_goals [%s]\n", cmp.Or(candidate.ID, candidate.Title), strings.Join(ids, ", "))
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
		ref = "있음 (goal_show(goal:\"" + goal.ID + "\", design:true)로 현재 등록본 확인)"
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

func designGoalCardRead(shown []string, goal graph.Goal, tasks []graph.Task, edges []graph.Edge) bool {
	if len(shown) == 0 {
		return false
	}
	card, err := graph.FormatGoalCard(goal, tasks, edges)
	if err != nil {
		return false
	}
	for _, output := range shown {
		if strings.HasPrefix(output, card) {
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

func (e *Engine) designLiveDrafts(ctx context.Context, out *strings.Builder, drafts []store.DesignDraft, heading string, prior []codex.Item) error {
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
	return nil
}

const designRecentGoals = 40

// The result reports whether the room block included question material.
func (e *Engine) designGoals(ctx context.Context, out *strings.Builder, heading, roomID string) (bool, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return false, err
	}
	sort.Slice(goals, func(i, j int) bool { return goals[i].Seq > goals[j].Seq })
	roomIndex := slices.IndexFunc(goals, func(g graph.Goal) bool { return g.ID == roomID })
	recent := goals[:min(designRecentGoals, len(goals))]
	ids := make([]string, 0, len(recent)+1)
	for _, goal := range recent {
		ids = append(ids, goal.ID)
	}
	if roomIndex >= len(recent) {
		ids = append(ids, roomID)
	}
	tasks, err := e.deps.Store.GoalTasks(ctx, ids)
	if err != nil {
		return false, err
	}
	byGoal := make(map[string][]graph.Task)
	for _, task := range tasks {
		byGoal[task.GoalID] = append(byGoal[task.GoalID], task)
	}
	var questionMaterial bool
	if roomIndex >= 0 {
		questionMaterial, err = e.writeDesignGoalRoom(ctx, out, heading, goals[roomIndex], byGoal[roomID])
		if err != nil {
			return false, err
		}
	}
	out.WriteString("\n" + heading + " Goals\n")
	for _, goal := range recent {
		fmt.Fprintf(out, "G-%d %s (%s) —", goal.Seq, goal.ID, goal.Title)
		for _, task := range byGoal[goal.ID] {
			fmt.Fprintf(out, " %s:%s", task.ID, task.Status)
		}
		out.WriteByte('\n')
	}
	return questionMaterial, nil
}

func (e *Engine) restartGoalRoom(ctx context.Context, out *strings.Builder, goalID string) (bool, error) {
	if goalID == "" {
		return false, nil
	}
	goal, err := e.deps.Store.GoalHeading(ctx, goalID)
	if err != nil {
		return false, err
	}
	tasks, err := e.deps.Store.GoalTasks(ctx, []string{goalID})
	if err != nil {
		return false, err
	}
	return e.writeDesignGoalRoom(ctx, out, "##", goal, tasks)
}

func (e *Engine) writeDesignGoalRoom(ctx context.Context, out *strings.Builder, heading string, goal graph.Goal, tasks []graph.Task) (bool, error) {
	questions, err := e.deps.Store.GoalOpenQuestions(ctx, goal.ID)
	if err != nil {
		return false, err
	}
	fmt.Fprintf(out, "\n%s Goal room\nG-%d %s (%s); status %s\nsummary: %s\n", heading, goal.Seq, goal.ID, goal.Title, graph.GoalStatus(tasks), goal.Summary)
	for _, task := range tasks {
		fmt.Fprintf(out, "Task %s/%s %s — %s\n", goal.ID, task.ID, task.Status, task.Title)
	}
	out.WriteString("\n열린 Task 질문 (현재 정본):\n")
	if len(questions) == 0 {
		out.WriteString("없음\n")
	}
	for _, question := range questions {
		out.WriteString(taskQuestionBlock(graph.TaskRef{GoalID: goal.ID, ID: question.TaskID}, question.Seq, question.Display))
	}
	return len(questions) > 0, nil
}
