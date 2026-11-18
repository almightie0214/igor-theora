package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) bindRunChecks(spec *agent.Spec, task graph.Task, worktree, base string, self, parent int64, lane bool) {
	spec.ObserveRun = func(ctx context.Context) func(context.Context) agent.RunCheck {
		before, beforeErr := e.deps.Store.WriterRuns(ctx, parent, self)
		open, last := map[int64]bool{}, int64(0)
		for _, run := range before {
			last = max(last, run.ID)
			open[run.ID] = run.Status == "running"
		}
		start := e.runTree(ctx, worktree, base)
		return func(ctx context.Context) agent.RunCheck {
			ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			check := agent.RunCheck{StartTree: start, EndTree: e.runTree(ctx, worktree, base)}
			after, err := e.deps.Store.WriterRuns(ctx, parent, self)
			check.WritersIncomplete = beforeErr != nil || err != nil
			for _, run := range after {
				if run.Status == "running" || beforeErr == nil && run.ID > last {
					open[run.ID] = true
				}
			}
			var ids []int64
			for id, writer := range open {
				if writer {
					ids = append(ids, id)
				}
			}
			slices.Sort(ids)
			for _, id := range ids {
				check.OtherWriters = append(check.OtherWriters, strconv.FormatInt(id, 10))
			}
			return check
		}
	}
	spec.CheckTestsRun = func(ctx context.Context, refs []string) error {
		if len(refs) == 0 {
			return nil
		}
		runs, err := e.checkRuns(ctx, task)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			check, err := e.resolveCheck(ctx, runs, ref)
			if err != nil || lane && check.run.ID != self {
				return fmt.Errorf("tests_run %q: 같은 attempt의 %srun 실행 참조(<run_id>/<call_id>)가 필요합니다", ref, map[bool]string{true: "자기 lane ", false: "구현자 또는 lane "}[lane])
			}
		}
		return nil
	}
}

func (e *Engine) runTree(ctx context.Context, worktree, base string) string {
	tree, _, err := e.deps.Git.SubmitTree(ctx, worktree, base)
	if err != nil {
		e.deps.Logger.Warn("run tree unavailable", "error", err)
		return ""
	}
	return tree
}

// Runs uses the store's retry/reopen boundary; a reused attempt number is not an identity.
func (e *Engine) checkRuns(ctx context.Context, task graph.Task) ([]store.Run, error) {
	roots, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return nil, err
	}
	var runs []store.Run
	for _, root := range roots {
		if root.Stage != "implement" || !store.AttemptExecutionRoot(root) {
			continue
		}
		runs = append(runs, root)
		children, err := e.deps.Store.LaneRuns(ctx, root.ID)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			if child.Stage == "implement" && child.GoalID == store.LanesGoal && child.TaskID == store.LanesTask {
				runs = append(runs, child)
			}
		}
	}
	return runs, nil
}

type citedCheck struct {
	ref    string
	callID string
	run    store.Run
	seq    int64
	check  agent.RunCheck
	output string
}

func (e *Engine) resolveCheck(ctx context.Context, runs []store.Run, ref string) (citedCheck, error) {
	result := citedCheck{ref: ref}
	n, call, err := agent.ParseRunReference(ref)
	if err != nil {
		return result, err
	}
	result.callID = call
	index := slices.IndexFunc(runs, func(run store.Run) bool { return run.ID == n })
	if index < 0 {
		return result, fmt.Errorf("execution outside attempt")
	}
	result.run = runs[index]
	seq, payload, err := e.deps.Store.RunCommandRecord(ctx, n, call)
	if err != nil {
		return result, err
	}
	var value struct {
		Check  agent.RunCheck `json:"run_check"`
		Output string         `json:"output"`
	}
	if err := json.Unmarshal([]byte(payload), &value); err != nil {
		return result, err
	}
	result.seq, result.check, result.output = seq, value.Check, value.Output
	return result, nil
}

// Both live review and restart assemble evidence solely from durable submissions and executions.
func (e *Engine) implementerChecks(ctx context.Context, a *attemptState) (string, []string, error) {
	runs, err := e.checkRuns(ctx, a.task)
	if err != nil {
		return "", nil, err
	}
	var refs []string
	for _, run := range runs {
		submissions, err := e.deps.Store.SubmittedArguments(ctx, run.ID)
		if err != nil {
			return "", nil, err
		}
		submissions = append(submissions, run.Result)
		for _, raw := range submissions {
			var submit agent.Submit
			if json.Unmarshal([]byte(raw), &submit) == nil {
				refs = append(refs, submit.TestsRun...)
			}
		}
	}
	if a.submit != nil {
		refs = append(refs, a.submit.TestsRun...)
	}
	latest, unresolved := map[string]citedCheck{}, map[string]bool{}
	for _, ref := range refs {
		check, err := e.resolveCheck(ctx, runs, ref)
		if err != nil {
			unresolved[ref] = true
			continue
		}
		argv, _ := json.Marshal(check.check.Argv)
		if previous, ok := latest[string(argv)]; !ok || previous.seq < check.seq {
			latest[string(argv)] = check
		}
	}
	return e.checksText(ctx, a, latest, unresolved)
}

func (e *Engine) checksText(ctx context.Context, a *attemptState, latest map[string]citedCheck, unresolved map[string]bool) (string, []string, error) {
	tree := ""
	if len(latest) > 0 {
		var err error
		tree, err = e.deps.Git.TaskCommitTree(ctx, a.candidate)
		if err != nil {
			return "", nil, err
		}
	}
	var checks []citedCheck
	for _, check := range latest {
		checks = append(checks, check)
	}
	slices.SortFunc(checks, func(x, y citedCheck) int {
		if x.seq < y.seq {
			return -1
		}
		if x.seq > y.seq {
			return 1
		}
		return 0
	})
	changes, err := e.checkChanges(ctx, a.candidate, tree, checks)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	var bases []string
	for _, entry := range checks {
		check := entry.check
		b.WriteString(entry.text(tree))
		for _, base := range []string{check.StartTree, check.EndTree} {
			if base != "" && !slices.Contains(bases, base) {
				bases = append(bases, base)
			}
		}
		if check.StartTree != "" {
			encoded, _ := json.Marshal(changes[check.StartTree])
			fmt.Fprintf(&b, "  이 실행 뒤 바뀐 파일(시작→후보): %s\n", encoded)
		}
	}
	var invalid []string
	for ref := range unresolved {
		invalid = append(invalid, ref)
	}
	slices.Sort(invalid)
	for _, ref := range invalid {
		fmt.Fprintf(&b, "- 참조를 풀 수 없음: %q\n", ref)
	}
	return b.String(), bases, nil
}

// A review has one fixed candidate; identical start trees share its diff.
func (e *Engine) checkChanges(ctx context.Context, candidate, tree string, checks []citedCheck) (map[string][]string, error) {
	changes := map[string][]string{tree: {}}
	for _, check := range checks {
		start := check.check.StartTree
		if start == "" {
			continue
		}
		if _, known := changes[start]; known {
			continue
		}
		files, err := e.deps.Git.ChangedFiles(ctx, start, candidate)
		if err != nil {
			return nil, err
		}
		changes[start] = files
	}
	return changes, nil
}

func (entry citedCheck) text(tree string) string {
	check := entry.check
	argv, _ := json.Marshal(check.Argv)
	verdict, writers := "후보와 다름", "없음"
	if len(check.OtherWriters) > 0 {
		writers = strings.Join(check.OtherWriters, ", ")
	}
	if check.WritersIncomplete {
		writers = "확인 미완료 (확인된 run: " + writers + ")"
	}
	if tree != "" && check.StartTree == tree && check.EndTree == tree && len(check.OtherWriters) == 0 && !check.WritersIncomplete {
		verdict = "후보와 같음"
	}
	return fmt.Sprintf("- %s · r%d · %s · exit %d · 시작 %s · 끝 %s · 다른 쓰기 run %s · %s\n", entry.ref, entry.run.Round, argv, check.ExitCode, check.StartTree, check.EndTree, writers, verdict)
}

func (e *Engine) runOutputs(task graph.Task, id int64) string {
	return filepath.Join(e.attemptOutputs(task, task.Attempt), fmt.Sprintf("run%d", id))
}

func (e *Engine) checkOutput(ctx context.Context, task graph.Task, ref string) (string, error) {
	runs, err := e.checkRuns(ctx, task)
	if err != nil {
		return "", err
	}
	check, err := e.resolveCheck(ctx, runs, ref)
	if err != nil {
		return "", err
	}
	dir := e.runOutputs(task, check.run.ID)
	output, err := agent.ReadRunOutput(dir, check.callID)
	if err == nil {
		return output, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	return check.output, nil
}
