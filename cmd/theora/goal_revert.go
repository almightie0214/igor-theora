package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type revertRepository interface {
	RevertCommit(context.Context, string, string, string) (string, error)
	ChangedFiles(context.Context, string, string) ([]string, error)
	IsAncestor(context.Context, string, string) (bool, error)
}

type goalExistsError struct{ id string }

func (e *goalExistsError) Error() string { return "Goal already exists: " + e.id }

type goalRevertActions struct {
	open  func(context.Context, string) (revertRepository, error)
	start func(string) error
}

type revertLanding struct {
	task     graph.Task
	from, to string
	files    []string
}

func openRevertRepository(ctx context.Context, project string) (revertRepository, error) {
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, err
	}
	return gitops.Open(ctx, project, cfg.Project.Branch)
}

func goalRevertCommand(ctx context.Context, s *store.Store, a arguments, out io.Writer, open func(context.Context, string) (revertRepository, error)) (int, error) {
	return goalRevert(ctx, s, a.project, a.values[0], out, goalRevertActions{
		open: open,
		start: func(id string) error {
			_, err := executionCommand(ctx, s, a.project, "goal", "start", id, io.Discard)
			return err
		},
	})
}

func goalRevert(ctx context.Context, s *store.Store, project, goalArg string, out io.Writer, actions goalRevertActions) (int, error) {
	id, err := resolveGoalArg(ctx, s, goalNumbers(project), goalArg)
	if err != nil {
		return commandCode(err), err
	}
	goal, err := s.Goal(ctx, id)
	if err != nil {
		return 2, err
	}
	tasks, err := s.Tasks(ctx, id)
	if err != nil {
		return 1, err
	}
	if status := graph.GoalStatus(tasks); status != "done" && status != "closed" {
		return 2, errors.New(lang.Text(lang.Current(), "완료되거나 닫힌 Goal만 되돌릴 수 있습니다"))
	}
	dependent, err := revertDependents(ctx, s, project, id)
	if err != nil {
		return commandCode(err), err
	}
	landings, code, err := revertLandings(ctx, s, project, tasks, actions.open)
	if err != nil {
		return code, err
	}
	card, parsed, edges, err := revertCard(project, goal, landings, dependent)
	if err != nil {
		return 2, err
	}
	if _, err := s.Goal(ctx, card.ID); err == nil {
		return 2, taskCommandMessage{cause: &goalExistsError{id: card.ID}, text: fmt.Sprintf(lang.Text(lang.Current(), "되돌림 Goal이 이미 있습니다: %s"), card.ID)}
	} else if !errors.Is(err, store.ErrGoalNotFound) {
		return 1, err
	}
	if err := s.AddGoal(ctx, card, parsed, edges); err != nil {
		return 1, err
	}
	created, err := s.Goal(ctx, card.ID)
	if err != nil {
		return 1, err
	}
	label := goalNumbers(project).Label(created.Seq)
	if _, err := fmt.Fprintln(out, label); err != nil {
		return 1, err
	}
	if err := actions.start(card.ID); err != nil {
		return 1, fmt.Errorf(lang.Text(lang.Current(), "되돌림 Goal %s 등록됨; 시작 요청 실패: %w"), label, err)
	}
	return 0, nil
}

func revertDependents(ctx context.Context, s *store.Store, project, id string) ([]string, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	edges, err := s.Edges(ctx, id)
	if err != nil {
		return nil, err
	}
	dependent := map[string]bool{}
	var ids []string
	for _, edge := range edges {
		if edge.FromGoal == id && edge.GoalID != id && !dependent[edge.GoalID] {
			dependent[edge.GoalID] = true
			ids = append(ids, edge.GoalID)
		}
	}
	tasks, err := s.GoalTasks(ctx, ids)
	if err != nil {
		return nil, err
	}
	byGoal := map[string][]graph.Task{}
	for _, task := range tasks {
		byGoal[task.GoalID] = append(byGoal[task.GoalID], task)
	}
	var done []string
	for _, goal := range goals {
		if !dependent[goal.ID] {
			continue
		}
		status := graph.GoalStatus(byGoal[goal.ID])
		label := goalNumbers(project).Label(goal.Seq)
		if status != "done" && status != "closed" {
			return nil, &unknownSeq{message: fmt.Sprintf(lang.Text(lang.Current(), "열린 의존 Goal이 있습니다: %s"), label)}
		}
		if status == "done" {
			done = append(done, label)
		}
	}
	return done, nil
}

func revertLandings(ctx context.Context, s *store.Store, project string, tasks []graph.Task, open func(context.Context, string) (revertRepository, error)) ([]revertLanding, int, error) {
	var repo revertRepository
	var landings []revertLanding
	for _, task := range tasks {
		span, found, err := engine.MergeRange(ctx, s, task)
		if err != nil {
			return nil, 1, err
		}
		if !found {
			continue
		}
		if repo == nil {
			repo, err = open(ctx, project)
			if err != nil {
				return nil, 1, err
			}
		}
		head, err := repo.RevertCommit(ctx, span.From, span.To, "Revert "+task.GoalID+"/"+task.ID)
		if err != nil {
			return nil, 1, err
		}
		files, err := repo.ChangedFiles(ctx, span.To, head)
		if err != nil {
			return nil, 1, err
		}
		if len(files) > 0 {
			landings = append(landings, revertLanding{task: task, from: span.From, to: span.To, files: files})
		}
	}
	if len(landings) == 0 {
		return nil, 2, errors.New(lang.Text(lang.Current(), "되돌릴 변경이 없습니다"))
	}
	ordered, err := orderRevertLandings(ctx, repo, landings)
	return ordered, 1, err
}

func orderRevertLandings(ctx context.Context, repo revertRepository, landings []revertLanding) ([]revertLanding, error) {
	var ordered []revertLanding
	for _, landing := range landings {
		at := len(ordered)
		for i, prior := range ordered {
			older, err := repo.IsAncestor(ctx, landing.to, prior.to)
			if err != nil {
				return nil, err
			}
			if older && landing.to != prior.to {
				continue
			}
			newer, err := repo.IsAncestor(ctx, prior.to, landing.to)
			if err != nil {
				return nil, err
			}
			if !newer || landing.to == prior.to {
				return nil, errors.New(lang.Text(lang.Current(), "착륙 범위를 조상 관계로 정렬할 수 없습니다"))
			}
			if at == len(ordered) {
				at = i
			}
		}
		ordered = append(ordered, revertLanding{})
		copy(ordered[at+1:], ordered[at:])
		ordered[at] = landing
	}
	return ordered, nil
}

func revertCard(project string, target graph.Goal, landings []revertLanding, dependent []string) (graph.Goal, []graph.Task, []graph.Edge, error) {
	language := lang.Current()
	spec := fmt.Sprintf(lang.Text(language, "대상 Goal: %s"), goalNumbers(project).Label(target.Seq))
	if len(dependent) > 0 {
		spec += "\n" + fmt.Sprintf(lang.Text(language, "완료된 의존 Goal: %s"), strings.Join(dependent, ", "))
	}
	entries := []map[string]any{}
	for i, landing := range landings {
		touches, _ := graph.GoalReviewPaths([]graph.Task{{Touches: landing.files}})
		entry := map[string]any{"id": fmt.Sprintf("t%d", landing.task.Seq), "title": lang.Text(language, "Task 되돌리기"), "touches": touches,
			"spec": fmt.Sprintf(lang.Text(language, "대상 Task: T-%d · %s/%s\n범위: %s..%s\n\n엔진이 되돌림 commit을 worktree에 두었다. 바꿀 것이 없으면 바로 submit한다. 충돌 round가 열리면 되돌림과 그 뒤 main 변경의 의도를 함께 지켜 풀고 되돌림 밖의 변경을 더하지 않는다. 전체 검사는 gate가 한다."), landing.task.Seq, landing.task.GoalID, landing.task.ID, landing.from, landing.to)}
		if i > 0 {
			entry["deps"] = []string{fmt.Sprintf("t%d", landings[i-1].task.Seq)}
		}
		entries = append(entries, entry)
	}
	data, err := json.Marshal(map[string]any{"id": fmt.Sprintf("revert-%d", target.Seq), "title": lang.Text(language, "Goal 되돌리기"), "spec": spec, "tasks": entries})
	if err != nil {
		return graph.Goal{}, nil, nil, err
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return graph.Goal{}, nil, nil, err
	}
	for i := range tasks {
		tasks[i].Reverts = landings[i].task.GoalID + "/" + landings[i].task.ID
	}
	return goal, tasks, edges, nil
}

func (c *consoleControl) goalRevert(ctx context.Context, target consoleTarget, arg string, out io.Writer, open func(context.Context, string) (revertRepository, error)) (int, error) {
	return goalRevert(ctx, target.Store, target.Path, arg, out, goalRevertActions{
		open: open,
		start: func(id string) error {
			control, err := target.Store.ExecutionControl(ctx)
			if err != nil {
				return err
			}
			source, err := consoleProjectSources(target.Path).resolve("")
			if err != nil {
				return err
			}
			_, _, err = c.execute(ctx, target, consoleExecutionInput{Project: source.ID, Scope: "goal", Action: "start", Target: &id, Expected: &control.Generation})
			return err
		},
	})
}
