package engine

import (
	"encoding/json"
	"fmt"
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
	goal, tasks, edges, err := graph.ParseGoalSpec(card)
	if err != nil {
		return "", err
	}
	warnings, err := a.e.designWarnings(a.ctx, a.chat, goal, edges)
	if err != nil {
		return "", err
	}
	draftID, revision, err := a.e.deps.Store.SaveDesignTurnDraft(a.ctx, a.chat, a.turn, args.ID, card, a.e.deps.Clock.Now())
	if err != nil {
		return "", err
	}
	width := graph.GraphWidth(goal.ID, tasks, edges)
	line := width.String()
	if width.Warn() {
		line = "warning: " + line
	}
	return fmt.Sprintf("saved %s revision %d: %s tasks %d edges %d\n%s%s", draftID, revision, goal.ID, len(tasks), len(edges), line, warnings), nil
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
	stored, _, _, err := graph.ParseGoalSpec(body)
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
