package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (a designActions) SaveDraft(args agent.DraftArguments) (string, error) {
	design, raw, err := a.mergeDraft(args)
	if err != nil {
		return "", err
	}
	card, err := designDraftCard(design, raw)
	if err != nil {
		return "", err
	}
	goal, tasks, edges, err := graph.ParseDraftGoalSpec(card)
	if err != nil {
		return "", err
	}
	warnings, err := a.e.designWarnings(a.ctx, a.chat, goal, tasks, edges)
	if err != nil {
		return "", err
	}
	line, err := a.e.draftWidthLine(a.ctx, goal, tasks, edges)
	if err != nil {
		return "", err
	}
	draftID, revision, err := a.e.deps.Store.SaveDesignTurnDraft(a.ctx, a.chat, a.turn, args.ID, card, a.e.deps.Clock.Now())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("saved %s revision %d: %s tasks %d edges %d\n%s%s", draftID, revision, cmp.Or(goal.ID, goal.Title), len(tasks), len(edges), line, warnings), nil
}

func (e *Engine) draftWidthLine(ctx context.Context, goal graph.Goal, tasks []graph.Task, edges []graph.Edge) (string, error) {
	refs := draftReviewRefs(goal.ID, tasks, edges)
	var review map[string]bool
	if len(refs) > 0 {
		var err error
		review, err = e.deps.Store.ReviewTasks(ctx, refs)
		if err != nil {
			return "", err
		}
	}
	localTasks := append([]graph.Task(nil), tasks...)
	for i := range localTasks {
		if review[goal.ID+"/"+localTasks[i].ID] {
			localTasks[i].GoalReview = true
		}
	}
	localEdges := append([]graph.Edge(nil), edges...)
	for i := range localEdges {
		if src := localEdges[i].SourceGoal(); src != goal.ID && review[src+"/"+localEdges[i].From] {
			localEdges[i].FromReview = true
		}
	}
	width := graph.GraphWidth(goal.ID, localTasks, localEdges)
	line := width.String()
	if width.Warn() {
		line = "warning: " + line
	}
	return line, nil
}

func draftReviewRefs(goalID string, tasks []graph.Task, edges []graph.Edge) []graph.TaskRef {
	seen := make(map[taskKey]bool)
	var refs []graph.TaskRef
	add := func(g, id string) {
		if g == "" || id == "" {
			return
		}
		k := taskKey{g, id}
		if !seen[k] {
			seen[k] = true
			refs = append(refs, graph.TaskRef{GoalID: g, ID: id})
		}
	}
	for _, task := range tasks {
		if !task.GoalReview {
			add(goalID, task.ID)
		}
	}
	for _, edge := range edges {
		if src := edge.SourceGoal(); src != goalID {
			add(src, edge.From)
		}
	}
	return refs
}

func (a designActions) mergeDraft(args agent.DraftArguments) (string, json.RawMessage, error) {
	if args.ID == "" {
		if args.Design == nil || args.Goal == nil {
			return "", nil, fmt.Errorf("id is required unless both design and goal are supplied for a new draft")
		}
		return *args.Design, args.Goal, nil
	}
	body, err := a.storedDraftBody(args.ID)
	if err != nil {
		return "", nil, err
	}
	if args.Design != nil && args.Goal != nil {
		return *args.Design, args.Goal, nil
	}
	stored, _, _, err := graph.ParseDraftGoalSpec(body)
	if err != nil {
		return "", nil, err
	}
	design := stored.Design
	if args.Design != nil {
		design = *args.Design
	}
	for i, edit := range args.Edits {
		if count := strings.Count(design, edit.Old); count != 1 {
			return "", nil, fmt.Errorf("edits[%d].old must occur exactly once in design; found %d matches", i+1, count)
		}
		design = strings.Replace(design, edit.Old, edit.New, 1)
	}
	raw := args.Goal
	if raw == nil {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			return "", nil, err
		}
		delete(fields, "design")
		raw, err = json.Marshal(fields)
	}
	return design, raw, err
}

func (a designActions) storedDraftBody(id string) ([]byte, error) {
	if _, ok := graph.ParseDraftID(id); !ok {
		return nil, fmt.Errorf("invalid draft id %q: expected D-<n>", id)
	}
	drafts, err := a.e.deps.Store.DesignDrafts(a.ctx, a.chat)
	if err != nil {
		return nil, err
	}
	for _, draft := range drafts {
		if draft.ID == id {
			return draft.Body, nil
		}
	}
	return nil, fmt.Errorf("stored draft %q not found in this chat; omit id with both design and goal for a new draft", id)
}

func (e *Engine) designDependencyWarnings(ctx context.Context, goalID string, draftTasks []graph.Task, edges []graph.Edge) (string, error) {
	inCard := make(map[taskKey]bool, len(draftTasks))
	for _, task := range draftTasks {
		inCard[taskKey{goalID, task.ID}] = true
	}
	refs := draftExternalDepRefs(goalID, inCard, edges)
	if len(refs) == 0 {
		return "", nil
	}
	var sources []string
	for _, ref := range refs {
		if !slices.Contains(sources, ref.goal) {
			sources = append(sources, ref.goal)
		}
	}
	tasks, err := e.deps.Store.GoalTasks(ctx, sources)
	if err != nil {
		return "", err
	}
	known := make(map[taskKey]bool, len(tasks))
	for _, task := range tasks {
		known[taskKey{task.GoalID, task.ID}] = true
	}
	var out strings.Builder
	for _, ref := range refs {
		if !known[ref] {
			fmt.Fprintf(&out, "\nwarning: dependency %s/%s is not registered", ref.goal, ref.task)
		}
	}
	return out.String(), nil
}

func draftExternalDepRefs(goalID string, inCard map[taskKey]bool, edges []graph.Edge) []taskKey {
	seen := make(map[taskKey]bool)
	var refs []taskKey
	for _, edge := range edges {
		ref := taskKey{edge.SourceGoal(), edge.From}
		external := ref.goal != goalID || (goalID != "" && !inCard[ref])
		if external && !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	return refs
}
