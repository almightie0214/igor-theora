package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

// The land result is the authority for generated Tasks, not an ID prefix.
func (e *Engine) taskLand(ctx context.Context, task graph.Task) (*release.Result, error) {
	if task.ID == "goal-review" {
		run, err := e.deps.Store.LastRun(ctx, ref(task), "goal_review")
		if errors.Is(err, store.ErrRunNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if run.Status != "succeeded" || run.Result == "" {
			return nil, nil
		}
		var value goalReviewResult
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return nil, err
		}
		return &release.Result{Needs: value.Needs, Findings: value.Findings, AddedTask: value.AddedTask}, nil
	}
	before := int64(1<<63 - 1)
	for {
		run, err := e.deps.Store.PriorLandRun(ctx, before, task.GoalID)
		if errors.Is(err, store.ErrRunNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		before = run.ID
		if run.Result == "" {
			continue
		}
		var value release.Result
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return nil, err
		}
		if value.AddedTask == task.ID {
			return &value, nil
		}
	}
}

func (h releaseHost) planTask(ctx context.Context, r *release.Run, output string) (*graph.Task, error) {
	e := h.e
	tasks, err := e.deps.Store.Tasks(ctx, r.Task.GoalID)
	if err != nil {
		return nil, err
	}
	kind := r.Result.Needs
	id := landTaskID(tasks, kind)
	count, err := e.landFixCount(ctx, tasks)
	if err != nil {
		return nil, err
	}
	if kind == "fix" && count >= 3 {
		r.Result.FixLimit = true
		return nil, e.landTaskStop(ctx, r, "Goal landing fix_limit: three fix Tasks already exist. Human decision required.")
	}
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return nil, err
	}
	task := graph.Task{GoalID: r.Task.GoalID, ID: id, Title: "Landing " + kind, Touches: r.Result.Files}
	if kind == "sync" {
		commits, err := repo.UpstreamLog(ctx, r.Result.Head, r.Result.Main)
		if err != nil {
			return nil, err
		}
		task.Spec = fmt.Sprintf("Goal 브랜치에 main(`%s`)을 병합한다. 각 충돌 파일에서 양쪽 변경의 의도를 모두 지켜라.\n\n충돌 파일:\n%s\n\n그 사이 main에 들어온 commit:\n%s", shortID(r.Result.Main), strings.Join(task.Touches, "\n"), strings.Join(commits, "\n"))
	} else if r.Result.Verdict != nil || len(r.Result.Findings) > 0 {
		task.Touches = nil
		for _, f := range r.Result.Findings {
			task.Touches = append(task.Touches, f.File)
		}
		task.Spec = "Goal 착륙 review findings를 고치거나 근거를 적어 거절한다.\n" + agent.BuildRoundMessage(1, "", r.Result.Findings)
	} else {
		files, err := repo.ChangedFiles(ctx, r.Base, r.Candidate)
		if err != nil {
			return nil, err
		}
		task.Touches = landTouches(files)
		task.Spec = "Goal 착륙 gate 실패를 고친다.\n" + agent.BuildRoundMessage(1, output, nil)
	}
	task.Touches = sortedPaths(task.Touches)
	if len(task.Touches) == 0 {
		r.Result.EmptyTouches = true
		text := "Goal landing empty_touches: no paths for " + kind + " Task. Human decision required."
		if err := e.landTaskStop(ctx, r, text); err != nil {
			return nil, err
		}
		return nil, &agent.RunError{Failure: string(graph.InternalError), Cause: errors.New(text)}
	}
	if err := e.recordLandTask(ctx, r, task); err != nil {
		return nil, err
	}
	return &task, nil
}

func (e *Engine) landTaskStop(ctx context.Context, r *release.Run, text string) error {
	data, err := json.Marshal(map[string]any{"maestro": "limit reached", "operator_message": map[string]string{"by": "maestro", "text": text}})
	if err != nil {
		return err
	}
	return e.deps.Store.AppendEvent(ctx, r.RunID, "note", string(data), e.deps.Clock.Now())
}

// Record the full addition before either result publication or Task insertion.
func (e *Engine) recordLandTask(ctx context.Context, r *release.Run, task graph.Task) error {
	value := *r.Result
	value.AddedTask = task.ID
	data, err := json.Marshal(map[string]any{"land_addition": map[string]any{"task": task, "result": value, "usage": r.Usage}})
	if err != nil {
		return err
	}
	if err := e.deps.Store.AppendEvent(ctx, r.RunID, "note", string(data), e.deps.Clock.Now()); err != nil {
		return err
	}
	r.Result.AddedTask = task.ID
	return nil
}

func (e *Engine) landFixCount(ctx context.Context, tasks []graph.Task) (int, error) {
	count := 0
	for _, task := range tasks {
		value, err := e.taskLand(ctx, task)
		if err != nil {
			return 0, err
		}
		if value != nil && value.Needs == "fix" {
			count++
		}
	}
	return count, nil
}

func landTaskID(tasks []graph.Task, kind string) string {
	used := map[string]bool{}
	for _, task := range tasks {
		used[task.ID] = true
	}
	for n := 1; ; n++ {
		id := fmt.Sprintf("%s-%d", kind, n)
		if !used[id] {
			return id
		}
	}
}

func sortedPaths(files []string) []string {
	set := map[string]bool{}
	for _, file := range files {
		if file == "" {
			continue
		}
		set[file] = true
	}
	out := make([]string, 0, len(set))
	for file := range set {
		out = append(out, file)
	}
	sort.Strings(out)
	return out
}

// Gate fixes declare changed directories; root files stay exact paths.
// Collapse the deepest directories only when needed for the 50-entry limit.
func landTouches(files []string) []string {
	dirs := make([]string, 0, len(files))
	for _, file := range files {
		if dir := path.Dir(file); dir != "." {
			file = dir + "/"
		}
		dirs = append(dirs, file)
	}
	files = sortedPaths(dirs)
	for len(files) > 50 {
		deepest := files[0]
		for _, file := range files {
			if strings.Count(file, "/") > strings.Count(deepest, "/") {
				deepest = file
			}
		}
		dir := path.Dir(strings.TrimSuffix(deepest, "/"))
		if dir == "." {
			return []string{"."}
		}
		next := []string{dir + "/"}
		for _, file := range files {
			if !strings.HasPrefix(file, dir+"/") {
				next = append(next, file)
			}
		}
		files = sortedPaths(next)
	}
	return files
}

func (e *Engine) landTaskInput(ctx context.Context, a *attemptState) error {
	value, err := e.taskLand(ctx, a.task)
	if err != nil || value == nil {
		return err
	}
	if a.round == 1 && value.Needs == "fix" && len(value.Findings) > 0 {
		if !strings.Contains(a.feedback, "\n# Findings\n") {
			a.feedback += "\n" + agent.BuildRoundMessage(1, "", value.Findings)
		}
		a.findings = value.Findings
	}
	if value.Needs != "sync" || a.round != 1 || a.conflictTree != nil {
		return nil
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	commits, err := repo.UpstreamLog(ctx, value.Head, value.Main)
	if err != nil {
		return err
	}
	head, err := e.treeHead(ctx, a.worktree)
	if err != nil {
		return err
	}
	next := mergedNext{Kind: "conflict", Base: value.Main, PreviousBase: a.base, PreviousCandidate: head, Files: value.Files, Commits: commits}
	a.conflictTree = &mergedTree{Round: 0, Next: next}
	a.feedback += "\n" + conflictRoundMessage(1, next)
	return e.moveConflictTree(ctx, a)
}

func (e *Engine) enterTaskTree(ctx context.Context, a *attemptState) error {
	if err := e.landTaskInput(ctx, a); err != nil {
		return err
	}
	if err := e.moveConflictTree(ctx, a); err != nil {
		return err
	}
	// Round zero is sync preparation, not a submitted conflict fix round.
	if a.conflictTree != nil && a.conflictTree.Round == 0 && (a.submit == nil || a.round > 1) {
		a.capturedHead = ""
	}
	return nil
}

// Only landing-generated fix Tasks can use the base as their first candidate.
// The agent validates disposition coverage before capture; each response must
// reject its finding rather than claim a fix without a change.
func (e *Engine) unchangedLandFix(ctx context.Context, a *attemptState) (bool, error) {
	value, err := e.taskLand(ctx, a.task)
	if err != nil || value == nil || value.Needs != "fix" {
		return false, err
	}
	if len(value.Findings) == 0 {
		return true, nil
	}
	if len(a.submit.Dispositions) != len(value.Findings) {
		return false, nil
	}
	for _, disposition := range a.submit.Dispositions {
		if disposition.Action != "rejected" {
			return false, nil
		}
	}
	return true, nil
}

func (e *Engine) landTaskReview(ctx context.Context, a *attemptState) error {
	a.packet.UnchangedFix = false
	value, err := e.taskLand(ctx, a.task)
	if err != nil || value == nil {
		return err
	}
	a.packet.UnchangedFix = value.Needs == "fix" && a.candidate == a.base
	if value.Needs != "sync" {
		return nil
	}
	repo, err := e.repo(ctx, a.branch)
	if err != nil {
		return err
	}
	changed, err := repo.ChangedFiles(ctx, value.Head, a.candidate)
	if err != nil {
		return err
	}
	conflicts := make(map[string]bool, len(value.Files))
	for _, file := range value.Files {
		conflicts[file] = true
	}
	var outside []string
	for _, file := range changed {
		if !conflicts[file] {
			outside = append(outside, file)
		}
	}
	a.diffBases = []string{value.Head, value.Main}
	a.packet.SyncReview = fmt.Sprintf("이 Task는 main 동기화 충돌 해소다. 각 충돌 파일에서 양쪽 변경이 모두 지켜졌는지 본다.\nGoal head: %s\nmain: %s\n충돌 파일:\n%s\n각 충돌 파일을 diff from=%s path=<파일>(main에서 들어온 것과 해소)과 diff from=%s path=<파일>(Goal 쪽 변경과 해소)로 읽는다. 한쪽을 그대로 고른 해소는 한쪽 diff가 비어 보인다. 충돌 파일 밖의 변경도 아래 목록의 파일마다 diff from=%s path=<파일>로 본다.\n\n## Changes outside conflict files\n%s\n", value.Head, value.Main, strings.Join(value.Files, "\n"), value.Head, value.Main, value.Head, strings.Join(outside, "\n"))
	return nil
}
