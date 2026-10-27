package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) registerFix(ctx context.Context, run int64, result checkResult) error {
	failed := false
	for _, item := range result.Items {
		failed = failed || item.Result == "fail"
	}
	if !failed {
		return nil
	}
	fix, err := e.deps.Store.IsCheckFix(ctx, result.Goal)
	if err != nil || fix {
		return err
	}
	original, err := e.deps.Store.Goal(ctx, result.Goal)
	if err != nil {
		return err
	}
	tasks, err := e.deps.Store.Tasks(ctx, result.Goal)
	if err != nil {
		return err
	}
	touches, allowed := graph.GoalReviewPaths(tasks)
	language := lang.Current()
	id := fmt.Sprintf("check-%d", run)
	spec := fmt.Sprintf(lang.Text(language, "docs/design/%s.md와 원 Task spec을 지키며 착륙 확인 run %d의 실패 항목을 고친다. 실패 항목은 packet의 # Landing check에 있다. 전체 검사는 gate가 한다."), original.ID, run)
	goal := graph.Goal{ID: id, Title: lang.Text(language, "착륙 확인 실패를 고친다"), Summary: fmt.Sprintf(lang.Text(language, "원 Goal %s · %s"), original.ID, original.Title), Spec: spec}
	task := graph.Task{GoalID: id, ID: "fix", Title: fmt.Sprintf(lang.Text(language, "%s 착륙 확인 실패를 고친다"), original.Title), Spec: spec, Status: graph.Pending, Touches: touches, Allowed: allowed}
	if err := e.deps.Store.AddCheckFix(ctx, run, goal, []graph.Task{task}); err != nil {
		// A registration failure belongs to this check's inbox, not to engine startup.
		e.deps.Logger.Warn("landing check fix registration failed", "run", run, "goal", result.Goal, "error", err)
	}
	return nil
}

func (e *Engine) checkFixSource(ctx context.Context, goal string) (store.Run, checkResult, error) {
	runs, err := e.deps.Store.Runs(ctx, checkRef(), nil)
	if err != nil {
		return store.Run{}, checkResult{}, err
	}
	for _, run := range runs {
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return store.Run{}, checkResult{}, err
		}
		for _, event := range events {
			var link struct {
				Goal string `json:"fix_goal"`
			}
			if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &link) != nil || link.Goal != goal {
				continue
			}
			var result checkResult
			err := json.Unmarshal([]byte(run.Result), &result)
			return run, result, err
		}
	}
	return store.Run{}, checkResult{}, nil
}

type checkFixInput struct{ text, dir string }

func (e *Engine) loadCheckFix(ctx context.Context, a *attemptState) error {
	run, result, err := e.checkFixSource(ctx, a.task.GoalID)
	if err != nil || run.ID == 0 {
		return err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	a.checkInput = &checkFixInput{
		text: fmt.Sprintf("\n# Landing check\n\nRun: %d\n%s\n이미지는 look{evidence}로 이름을 지정해 본다.\n", run.ID, data),
		dir:  e.checkEvidence(result.Goal, run.ID),
	}
	return nil
}

func applyCheckFix(input *checkFixInput, spec *agent.Spec) {
	if input == nil || (spec.Role != "implementer" && spec.Role != "reviewer") {
		return
	}
	if spec.Prior != nil {
		spec.RoundMessage += input.text
	} else {
		spec.Packet += input.text
	}
	namePattern := regexp.MustCompile(`^look-[1-9][0-9]*\.(png|jpg|jpeg)$`)
	spec.Look = func(_ context.Context, args agent.LookRequest) (string, codex.Image, error) {
		if args.Image != nil || args.Path != "" || args.URL != "" || !namePattern.MatchString(args.Evidence) {
			return "", codex.Image{}, errors.New("only a landing check evidence name is allowed")
		}
		image, err := checkPathImage(input.dir, filepath.Base(args.Evidence))
		return args.Evidence, image, err
	}
}
