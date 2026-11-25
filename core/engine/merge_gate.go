package engine

import (
	"context"
	"errors"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Read and classify the publishing head before any direct-completion path.
func (e *Engine) mergeGateHead(ctx context.Context, a *attemptState) (string, error) {
	head, err := e.goalHead(ctx, a.task.GoalID)
	if err != nil {
		return "", err
	}
	absent, err := e.gateAbsent(ctx, head)
	if err != nil {
		return "", err
	}
	result := a.result.(*mergeResult)
	result.Gate = ""
	if absent {
		result.Gate = "absent"
	}
	return head, nil
}

// The merge row stays open while each check has its own gate row; the retry allowance covers that invocation, including every CAS iteration.
func (e *Engine) mergedGate(ctx context.Context, a *attemptState, tree, head, commit string, rerun *bool) (err error) {
	absent, readErr := e.gateAbsent(ctx, head)
	if readErr != nil {
		return readErr
	}
	if absent {
		a.result.(*mergeResult).Gate = "absent"
		return nil
	}
	outer := *a
	var failedID int64
	defer func() {
		*a = outer
		if a.job != nil && outer.runID != 0 {
			e.stageMu.Lock()
			a.job.mu.Lock()
			a.job.last = attemptRun{id: outer.runID, stage: outer.stage, open: true, round: outer.round}
			a.job.mu.Unlock()
			e.stageMu.Unlock()
		}
	}()
	a.worktree = tree
	err = e.stage(ctx, a, "gate", func() error {
		return e.gate(ctx, a, tree, head, true, head, commit)
	})
	failedID = a.runID
	if err == nil {
		return nil
	}
	if !*rerun && ctx.Err() == nil && failure(err) == graph.MergedGateFailed {
		packages := e.untouchedGatePackages(ctx, a.gateReport, commit, outer.base, outer.candidate)
		if len(packages) > 0 {
			if closeErr := e.closeStage(context.WithoutCancel(ctx), a, err, ""); closeErr != nil {
				return errors.Join(err, closeErr)
			}
			if noteErr := e.writeNote(ctx, outer.runID, map[string]any{"merged_gate_rerun": map[string]any{"gate_run": failedID, "packages": packages}}); noteErr != nil {
				return noteErr
			}
			*rerun = true
			err = e.stage(ctx, a, "gate", func() error { return e.gate(ctx, a, tree, head, true, head, commit) })
			failedID = a.runID
			if err == nil {
				return nil
			}
		}
	}
	return e.finishMergedGate(ctx, a, &outer, head, commit, failedID, err)
}

func (e *Engine) finishMergedGate(ctx context.Context, a, outer *attemptState, head, commit string, failedID int64, err error) error {
	// A human stop keeps the round: the merge row records where it stopped and its Continue names the same tree
	// the merged failure path would, so the next start continues that round instead of confirming a merge.
	if e.humanStop(a.job) && failure(err) == graph.StoppedCheck {
		if closeErr := e.closeStage(context.WithoutCancel(ctx), a, err, ""); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		setMergedNext(outer, head, commit, failedID, a.gateOutput)
		outer.stopped = a.stopped
		return err
	}
	if ctx.Err() == nil && failure(err) == graph.MergedGateFailed {
		end, loopErr := e.detectAttemptLoop(ctx, a, err)
		if loopErr != nil {
			return errors.Join(err, loopErr, e.closeStage(context.WithoutCancel(ctx), a, err, ""))
		}
		if end != nil {
			a.roundEnd, outer.roundEnd = end, end
			return errors.Join(err, e.closeStage(context.WithoutCancel(ctx), a, err, ""))
		}
		if closeErr := e.closeStage(context.WithoutCancel(ctx), a, err, ""); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		setMergedNext(outer, head, commit, failedID, a.gateOutput)
		return err
	}
	return errors.Join(err, e.closeStage(context.WithoutCancel(ctx), a, err, ""))
}

func setMergedNext(a *attemptState, head, commit string, run int64, output string) {
	next := &mergedNext{Base: head, Candidate: commit, GateRun: run}
	a.result.(*mergeResult).Continue = next
	a.mergedTree = &mergedTree{Next: *next, PreviousBase: a.base, PreviousCandidate: a.candidate, Output: output, Round: a.round}
}

func (e *Engine) untouchedGatePackages(ctx context.Context, report gate.Report, commit, base, candidate string) []string {
	imports := failedGoPackages(report)
	if len(imports) == 0 {
		return nil
	}
	data, err := e.deps.Git.FileAt(ctx, commit, "go.mod")
	if err != nil {
		return nil
	}
	module := gateModule(data)
	if module == "" {
		return nil
	}
	files, err := e.deps.Git.ChangedFiles(ctx, base, candidate)
	if err != nil {
		return nil
	}
	return gateRerunPackages(report, data, files)
}

// Maps complete Go test failures from the caller's merged module and candidate changes, without inspecting a repository.
func gateRerunPackages(report gate.Report, data []byte, files []string) []string {
	imports, module := failedGoPackages(report), gateModule(data)
	if len(imports) == 0 || module == "" {
		return nil
	}
	for _, file := range files {
		if file == "go.mod" || file == "go.sum" || file == "theora.gate.json" {
			return nil
		}
	}
	var packages []string
	for _, pkg := range imports {
		dir := "."
		if pkg != module {
			if !strings.HasPrefix(pkg, module+"/") {
				return nil
			}
			dir = strings.TrimPrefix(pkg, module+"/")
		}
		if !gatePath(dir) || gatePackageTouched(dir, files) {
			return nil
		}
		packages = append(packages, dir)
	}
	return packages
}

func gatePackageTouched(dir string, files []string) bool {
	for _, file := range files {
		if dir == "." && !strings.Contains(file, "/") {
			return true
		}
		if dir != "." && strings.HasPrefix(file, dir+"/") {
			return true
		}
	}
	return false
}

func failedGoPackages(report gate.Report) []string {
	if report.Passed || len(report.Commands) == 0 {
		return nil
	}
	command := report.Commands[len(report.Commands)-1]
	if !goTestFailure(command) {
		return nil
	}
	format := regexp.MustCompile(`^FAIL\t([^\s]+)\t[0-9]+(?:\.[0-9]+)?s$`)
	seen := make(map[string]bool)
	for _, stream := range [][]byte{command.Stdout, command.Stderr} {
		text := string(stream)
		if strings.Contains(text, "[build failed]") || strings.Contains(text, "[setup failed]") {
			return nil
		}
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if !strings.HasPrefix(line, "FAIL\t") {
				continue
			}
			parts := format.FindStringSubmatch(line)
			if parts == nil || !gatePath(parts[1]) {
				return nil
			}
			seen[parts[1]] = true
		}
	}
	packages := make([]string, 0, len(seen))
	for pkg := range seen {
		packages = append(packages, pkg)
	}
	sort.Strings(packages)
	return packages
}

func goTestFailure(command gate.CommandResult) bool {
	return command.ExitCode != 0 && len(command.Argv) >= 2 && command.Argv[0] == "go" && command.Argv[1] == "test" && !command.StdoutTruncated && !command.StderrTruncated
}

func gateModule(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "module" {
			continue
		}
		if len(fields) != 2 {
			return ""
		}
		module := fields[1]
		if strings.HasPrefix(module, `"`) || strings.HasPrefix(module, "`") {
			var err error
			module, err = strconv.Unquote(module)
			if err != nil {
				return ""
			}
		}
		if !gatePath(module) || module == "." {
			return ""
		}
		return module
	}
	return ""
}

func gatePath(name string) bool {
	return name != "" && !path.IsAbs(name) && path.Clean(name) == name && name != ".." && !strings.HasPrefix(name, "../") && !strings.ContainsAny(name, "\\\x00 \t\r\n")
}
