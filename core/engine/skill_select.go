package engine

import (
	"context"
	"sort"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
)

// A private attempt snapshot keeps lane selections tied to their own run.
func (e *Engine) bindSkillSelection(spec *agent.Spec, a *attemptState, runID int64) {
	selection := *a
	selection.runID, selection.judgeInput = runID, nil
	spec.SelectSkills = func(ctx context.Context, skills []agent.Skill) ([]string, error) {
		return e.selectSkills(ctx, &selection, skills)
	}
}

func (e *Engine) selectSkills(ctx context.Context, a *attemptState, skills []agent.Skill) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(skills))
	candidates := make([]rankCandidate, 0, len(skills))
	for _, skill := range skills {
		names = append(names, skill.Name)
		candidates = append(candidates, rankCandidate{Document: skill.Description, Question: codex.JudgeQuestion{ID: skill.Name,
			Instructions: judgeDataInstruction + "Is this skill relevant to the current work or a current finding? Description: " + skill.Description,
			True:         "The current work or a current finding directly needs this guidance.",
			False:        "The current work and findings do not establish a need for this guidance."}})
	}
	sort.Strings(names)
	if len(names) == 0 {
		return names, nil
	}
	if a.stage == "goal_review" {
		goal, err := e.deps.Store.Goal(ctx, a.task.GoalID)
		if err != nil {
			a.judgeInput = &judgeInput{err: err}
		} else {
			a.packet.GoalTitle = goal.Title
		}
	}
	if err := e.prepareJudgeInput(ctx, a); err != nil {
		return nil, err
	}
	result, err := e.rankCandidates(ctx, rankRequest{purpose: "lessons", goal: a.task.GoalID, task: a.task.ID,
		runID: a.runID, state: a.judgeInput.state, candidates: candidates, attempt: a})
	scores := result.Scores
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	outcome := "ranked"
	if err == nil {
		if result.Method == "embedding" {
			sort.SliceStable(names, func(i, j int) bool { return scores[names[i]] > scores[names[j]] })
			names = names[:min(3, len(names))]
		} else {
			selected := make([]string, 0, len(names))
			for _, name := range names {
				if scores[name] >= .7 {
					selected = append(selected, name)
				}
			}
			names = selected
		}
	} else {
		outcome = err.Error()
		if result.Method == "embedding" {
			outcome = "judge_error"
		}
		scores = nil
	}
	note := map[string]any{"skills": map[string]any{"given": names, "scores": scores, "outcome": outcome, "input": result.Input, "method": result.Method}}
	if writeErr := e.writeNote(ctx, a.runID, note); writeErr != nil {
		e.deps.Logger.Warn("skill selection note failed", "run", a.runID, "reason", writeErr.Error())
	}
	return names, nil
}
