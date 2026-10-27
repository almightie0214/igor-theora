package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) submitNotice(ctx context.Context, a *attemptState, submit agent.Submit) (string, error) {
	if err := e.verifyTaskGit(ctx, a, a.gitExpected, a.runID); err != nil {
		return "", err
	}
	tree, files, err := e.deps.Git.SubmitTree(ctx, a.worktree, a.base)
	if err != nil {
		return "", fmt.Errorf("inspect submit tree: %w", err)
	}
	e.relevantNote(ctx, a, "submit_files", files)
	if notice, err := e.checkSubmitScope(a, submit, files); err != nil || notice != "" {
		return notice, err
	}
	notice, err := e.checkCause(ctx, a, submit, tree)
	if err != nil || notice != "" {
		return notice, err
	}
	if err := e.writeNote(ctx, a.runID, map[string]string{"task_git_submit": tree}); err != nil {
		return "", err
	}
	a.gitSubmitTree = tree
	return "", nil
}

func (e *Engine) checkSubmitScope(a *attemptState, submit agent.Submit, files []string) (string, error) {
	if len(a.task.Allowed) == 0 {
		return "", nil
	}
	files = slices.Clone(files)
	slices.Sort(files)
	var missing strings.Builder
	for _, file := range files {
		if graph.CoversPath(a.task.Allowed, file) {
			continue
		}
		match, valid := agent.AdjacentScope(file, a.task.Allowed, submit.Adjacent)
		if valid {
			continue
		}
		name, err := json.Marshal(file)
		if err != nil {
			return "", fmt.Errorf("encode submit path: %w", err)
		}
		fmt.Fprintf(&missing, "- %s %s\n", name, match)
	}
	if missing.Len() == 0 {
		return "", nil
	}
	return "submit scope notice: changes outside allowed paths\nNot submitted yet: 허용 경로 밖 변경의 파일별 근거가 없거나 DESIGN §3.5 규칙에 맞지 않는다.\n" +
		"같은 응답의 남은 호출은 버렸다. 이 안내는 finding이 아니므로 dispositions에 넣지 않는다. 쓰기 시점의 Direction check를 대신하지 않는다.\n" +
		"자신의 불필요한 변경을 되돌리거나, §3.5 규칙에 맞는 adjacent(2a는 check 포함)를 적거나, 필요한 경로는 ask_user로 allowed 확장을 요청한다. summary의 spec 예외 설명이나 이전 안내로는 제출할 수 없다. 규칙에 맞는 근거의 내용 타당성은 reviewer가 판정한다.\n" +
		"거절된 파일(JSON 문자열 경로와 판정; 잘렸으면 diff/status로 나머지를 확인):\n" + missing.String(), nil
}

func (e *Engine) storedSubmitNotice(ctx context.Context, a *attemptState, header string) (bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return false, fmt.Errorf("read submit scope runs: %w", err)
	}
	seen := false
	for _, run := range runs {
		if run.Stage != "implement" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return false, fmt.Errorf("read submit scope events for run %d: %w", run.ID, err)
		}
		for _, event := range events {
			if event.Kind != agent.ToolResult {
				continue
			}
			var item codex.Item
			if err := json.Unmarshal([]byte(event.Payload), &item); err != nil {
				return false, fmt.Errorf("parse submit scope event %d: %w", event.Seq, err)
			}
			first, _, _ := strings.Cut(item.Output, "\n")
			if item.Name == "submit" && first == header {
				seen = true
			}
		}
	}
	return seen, nil
}
