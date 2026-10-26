package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) taskPacket(ctx context.Context, a *attemptState) error {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		if goal.ID == a.task.GoalID {
			a.packet.GoalTitle, a.packet.GoalSpec = goal.Title, goal.Spec
			if goal.Design != "" {
				a.packet.GoalDesign = "docs/design/" + goal.ID + ".md"
			}
		}
	}
	a.packet.TaskID, a.packet.TaskTitle, a.packet.TaskSpec = a.task.ID, a.task.Title, a.task.Spec
	a.packet.Allowed = a.task.Allowed
	a.packet.TaskChecks = a.task.Checks
	branch, err := e.goalRef(a.task.GoalID)
	if err != nil {
		return err
	}
	a.packet.BaseCommit, a.packet.Branch = a.base, branch
	// Invalid definitions fail in the gate stage, not prepare; absence has no gate.
	definition, gateErr := e.loadGate(ctx, a.base)
	a.packet.GateAbsent = errors.Is(gateErr, gitops.ErrFileNotFound)
	a.packet.GateCommands, a.packet.RunAllow = definition.Commands, e.settings().RunAllow
	base := a.packetBase
	if base == "" {
		base = a.base
	}
	if err := e.selectionPacket(ctx, a, base); err != nil {
		return err
	}
	edges, err := e.deps.Store.Edges(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	for _, edge := range edges {
		if edge.GoalID != a.task.GoalID || edge.To != a.task.ID {
			continue
		}
		task, err := e.deps.Store.Task(ctx, graph.TaskRef{GoalID: edge.SourceGoal(), ID: edge.From})
		if err != nil {
			return err
		}
		title := task.Title
		if task.GoalID != a.task.GoalID {
			title = task.GoalID + "/" + task.ID + ": " + title
		}
		a.packet.Dependencies = append(a.packet.Dependencies, agent.PacketDependency{Title: title, MergedCommit: task.MergedCommit})
	}
	if err := e.loadCheckFix(ctx, a); err != nil {
		return err
	}
	return e.finishTaskPacket(ctx, a)
}

func (e *Engine) selectionPacket(ctx context.Context, a *attemptState, base string) error {
	a.lessons = ""
	if curatorTask(a.task.GoalID) {
		return nil
	}
	if a.stage == "prepare" && a.runID != 0 {
		if err := e.prepareJudgeInput(ctx, a); err != nil {
			return err
		}
	}
	a.lessons = e.readLessons(ctx, a, base)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.stage != "prepare" {
		e.fillRelevant(ctx, a)
	}
	return nil
}

func (e *Engine) agentSpec(ctx context.Context, a *attemptState, role string) agent.Spec {
	return e.agentSpecWith(ctx, a, role, e.settings())
}

func (e *Engine) agentSpecWith(ctx context.Context, a *attemptState, role string, s Settings) agent.Spec {
	model := attemptModel(a, s, role)
	writer := role == "implementer" || role == "curator"
	a.packet.Role, a.packet.Round = role, a.round
	l := s.Limits
	spec := agent.Spec{Role: role, Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate,
		ProjectContracts: filepath.Join(e.deps.ProjectPath, ".theora"), HarnessContract: e.deps.HarnessContract, RoleContracts: e.deps.RoleContractsDir, Packet: agent.BuildPacket(a.packet), PriorFindings: len(a.packet.PriorFindings), ProviderName: model.Provider, Model: model.Model, Effort: model.Effort, ServiceTier: model.ServiceTier,
		TheoraRules: e.deps.TheoraRules, Fallback: model.Fallback, ContextTokens: model.ContextTokens, OutputDir: e.attemptOutputs(a.task, a.task.Attempt),
		CacheKey: fmt.Sprintf("%s/%s/a%d/%s", a.task.GoalID, a.task.ID, a.task.Attempt, role),
		RunID:    strconv.FormatInt(a.runID, 10), TempDir: e.runTemp(a.runID, role), RunAllow: s.RunAllow, Clock: e.deps.Clock,
		Provider: e.attemptProvider(a, role), Logger: e.deps.Logger.With("task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage),
		Limits: agent.Limits{MaxTotalTokens: l.MaxTotalTokens, CompactionPercent: l.CompactionPercent,
			NoProgressWindow: l.NoProgressWindow, MaxRunDuration: l.MaxRunDuration, RunTimeout: l.RunTimeout},
		CheckSubmit: func() error { return e.checkBudgetWorktree(ctx, a) },
		ReadOutput: func(callID string) (string, error) {
			return e.deps.Store.ToolOutput(ctx, graph.TaskRef{GoalID: a.task.GoalID, ID: a.task.ID}, callID)
		},
		Sink: func(kind string, payload json.RawMessage) error {
			if writer && kind == agent.ModelResponse {
				var resp codex.Response
				if err := json.Unmarshal(payload, &resp); err != nil {
					return err
				}
				if !resp.Refresh {
					a.priorTarget = resp.Target()
				}
			}
			writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			return e.deps.Store.AppendEvent(writeCtx, a.runID, kind, string(payload), e.deps.Clock.Now())
		}}
	if path, _ := e.taskTree(a.task, a.task.Attempt); a.worktree != path {
		spec.OutputDir = ""
	}
	if role == "reviewer" {
		spec.Lessons = e.reviewerLessons(ctx, a)
		spec.DiffBases = a.diffBases
		a.reviewPrior.apply(&spec)
	} else if writer {
		if role == "implementer" {
			e.bindLanes(&spec, a, s)
			spec.Lessons = a.lessons
			fillAllowed(&spec, a.task.Allowed)
			spec.SubmitNotice = func(ctx context.Context, submit agent.Submit) (string, error) { return e.submitNotice(ctx, a, submit) }
		}
		spec.Prior, spec.RoundMessage, spec.PriorTarget = a.conversation, a.feedback, a.priorTarget
		spec.Continued = a.continuedFrom != 0 || a.outputOnly
		factor := 1
		if role == "implementer" {
			factor += a.budgetGrants
		}
		spec.Limits.MaxTotalTokens = factor*l.MaxTotalTokens - a.spentTokens
		spec.Limits.MaxRunDuration = time.Duration(factor)*l.MaxRunDuration - a.spentDuration
	}
	if role == "reviewer" && a.conflictTree != nil && a.conflictTree.Next.PreviousBase != a.conflictTree.Next.Base {
		next := a.conflictTree.Next
		note := fmt.Sprintf("이 후보는 통합 head `%s`를 병합한 뒤의 것이며 round %d은 충돌 해소였다", next.Base, a.conflictTree.Round+1)
		spec.Packet = strings.Replace(spec.Packet, "# Repository\n", "# Repository\n"+note+"\n", 1)
		spec.Packet += "\n# Conflict files\n" + strings.Join(next.Files, "\n")
	}
	applyCheckFix(a.checkInput, &spec)
	return spec
}

func fillAllowed(spec *agent.Spec, paths []string) {
	if len(paths) == 0 {
		return
	}
	allowed := append([]string(nil), paths...)
	spec.Allowed = allowed
	spec.AllowedPath = func(rel string) bool { return graph.CoversPath(allowed, rel) }
}

func agentModel(s Settings, role string) Role {
	model := s.Roles.Implementer
	if selected, ok := (map[string]Role{"cause": s.Roles.Reviewer, "reviewer": s.Roles.Reviewer, "maestro": s.Roles.Maestro, "briefer": s.Roles.Briefer, "curator": s.Roles.Curator, "retro": s.Roles.Retro, "checker": s.Roles.Checker, "librarian": s.Roles.Librarian})[role]; ok {
		model = selected
	}
	if role == "curator" && model.Provider == "" {
		model = s.Roles.Implementer
	}
	return model
}

func (e *Engine) agent(ctx context.Context, a *attemptState, role string) (agent.Result, error) {
	if role == "reviewer" {
		if err := e.reviewNotes(ctx, a); err != nil {
			return agent.Result{}, err
		}
	}
	spec := e.agentSpec(ctx, a, role)
	if role == "implementer" {
		basis, err := e.priorCache(ctx, a)
		if err != nil {
			return agent.Result{}, err
		}
		spec.PriorCache = basis
	}
	result, err := agent.Run(ctx, spec)
	a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
	return result, err
}

func (e *Engine) implement(ctx context.Context, a *attemptState) error {
	e.stopTaskCache(a.task)
	if err := e.goalFixInput(ctx, a); err != nil {
		return err
	}
	if err := e.moveConflictTree(ctx, a); err != nil {
		return err
	}
	if a.capturedHead != "" {
		return nil
	}
	if err := e.moveMergedTree(ctx, a); err != nil {
		return err
	}
	if err := e.implementNotes(ctx, a); err != nil {
		return err
	}
	if err := e.implementBudget(ctx, a); err != nil {
		return err
	}
	l := e.agentSpec(ctx, a, implementRole(a.task.GoalID)).Limits
	if l.MaxTotalTokens <= 0 || l.MaxRunDuration <= 0 {
		return &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "limit"}
	}
	result, err := e.agent(ctx, a, implementRole(a.task.GoalID))
	if laneErr := laneRecordError(a); laneErr != nil {
		err = &agent.RunError{Failure: string(graph.InternalError), Cause: errors.Join(laneErr, err)}
	}
	a.conversation = &result.Conversation
	if result.Question != nil {
		a.question = result.Question.Question
		a.result = result.Question
	} else if result.Submit != nil {
		a.submit, a.result = result.Submit, result.Submit
	}
	if err != nil {
		return err
	}
	if result.Submit == nil {
		return &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	return nil
}

func (e *Engine) implementNotes(ctx context.Context, a *attemptState) error {
	if err := e.continuationNote(ctx, a, a.continuedFrom); err != nil {
		return err
	}
	if a.outputOnly {
		return e.writeNote(ctx, a.runID, map[string]bool{"output_only": true})
	}
	return nil
}

func (e *Engine) continuationNote(ctx context.Context, a *attemptState, id int64) error {
	if id != 0 {
		data, err := stageContinuation([]byte("null"), id)
		if err != nil {
			return err
		}
		return e.deps.Store.AppendEvent(ctx, a.runID, "note", string(data), e.deps.Clock.Now())
	}
	return nil
}

func (e *Engine) captureCandidate(ctx context.Context, a *attemptState) (err error) {
	defer func() {
		if err == nil {
			err = e.checkBudgetCandidate(ctx, a)
		}
	}()
	if a.capturedHead != "" {
		a.candidate, a.capturedHead = a.capturedHead, ""
		a.result = map[string]string{"candidate_commit": a.candidate}
		return nil
	}
	if err := e.checkConflictMarkers(ctx, a); err != nil {
		return err
	}
	commit, err := e.deps.Git.Capture(ctx, a.worktree, gitops.Message{Summary: a.submit.Summary,
		Task: a.task.GoalID + "/" + a.task.ID, Attempt: a.task.Attempt, Round: a.round})
	if adopted, adoptErr := e.captureConflictHead(ctx, a, err); adopted || adoptErr != nil {
		return adoptErr
	}
	if errors.Is(err, gitops.ErrNothingToCommit) && a.round >= 2 && a.candidate != "" {
		a.result = map[string]any{"candidate_commit": a.candidate, "unchanged": true}
		return nil
	}
	if errors.Is(err, gitops.ErrNothingToCommit) && a.round == 1 {
		head, headErr := e.treeHead(ctx, a.worktree)
		if headErr != nil {
			return headErr
		}
		if head == a.base {
			allowed, allowErr := e.unchangedGoalFix(ctx, a)
			if allowErr != nil {
				return allowErr
			}
			if !allowed {
				return err
			}
		}
		a.candidate = head
		a.result = map[string]any{"candidate_commit": head, "unchanged": true}
		return nil
	}
	if err != nil {
		return err
	}
	a.candidate = commit
	a.result = map[string]string{"candidate_commit": commit}
	return nil
}

func (e *Engine) gateAbsent(ctx context.Context, commit string) (bool, error) {
	_, err := e.deps.Git.FileAt(ctx, commit, "theora.gate.json")
	if errors.Is(err, gitops.ErrFileNotFound) {
		return true, nil
	}
	return false, err
}

func (e *Engine) loadGate(ctx context.Context, commit string) (config.Gate, error) {
	data, err := e.deps.Git.FileAt(ctx, commit, "theora.gate.json")
	if err != nil {
		return config.Gate{}, fmt.Errorf("read theora.gate.json at %s: %w", commit, err)
	}
	definition, err := config.ParseGate(data)
	if err != nil {
		return config.Gate{}, fmt.Errorf("parse theora.gate.json at %s: %w", commit, err)
	}
	return definition, nil
}

func (e *Engine) gate(ctx context.Context, a *attemptState, path, commit string, merged bool, compared ...string) error {
	if err := e.checkGateLines(ctx, a, path, merged, compared); err != nil {
		return lineMeasurementFailure(ctx, a, err, merged)
	}
	return e.checkedGate(ctx, a, path, commit, merged, compared...)
}

func (e *Engine) checkedGate(ctx context.Context, a *attemptState, path, commit string, merged bool, compared ...string) error {
	candidateGate := candidateGateCheck(path, merged, compared)
	events := &gateEvents{engine: e, ctx: context.WithoutCancel(ctx), runID: a.runID}
	report, skipped, runErr := e.runGate(ctx, a, path, commit, compared, candidateGate, events.observe)
	for _, command := range report.Commands[events.delivered:] {
		events.write(command)
	}
	if events.err != nil {
		return events.err
	}
	skippedText := ""
	if skipped != nil {
		skippedText = fmt.Sprintf("skipped %d packages passed in gate run %d: %s\n", len(skipped.Packages), skipped.GateRun, strings.Join(skipped.Packages, ", "))
	}
	type commandRecord struct {
		Argv            []string `json:"argv"`
		ExitCode        int      `json:"exit_code"`
		StdoutTruncated bool     `json:"stdout_truncated"`
		StderrTruncated bool     `json:"stderr_truncated"`
		OutputEvent     int      `json:"output_event"`
		Skipped         string   `json:"skipped,omitempty"`
		Label           string   `json:"label,omitempty"`
		ExpectFailure   bool     `json:"expect_failure,omitempty"`
	}
	commands := make([]commandRecord, 0, len(report.Commands))
	for index, command := range report.Commands {
		commands = append(commands, commandRecord{Argv: command.Argv, ExitCode: command.ExitCode,
			StdoutTruncated: command.StdoutTruncated, StderrTruncated: command.StderrTruncated, OutputEvent: index + 1, Skipped: command.Skipped, Label: command.Label, ExpectFailure: command.ExpectFailure})
	}
	a.gateOutput = gate.Summary(report, a.runID, skippedText, runErr)
	a.gateReport = report
	checksKey := ""
	if candidateGate {
		var err error
		checksKey, err = candidateChecksKey(a)
		if err != nil {
			return err
		}
	}
	a.result = struct {
		ChecksKey string          `json:"checks_key,omitempty"`
		Commands  []commandRecord `json:"commands"`
		Passed    bool            `json:"passed"`
		Output    string          `json:"output"`
		Affected  any             `json:"affected,omitempty"`
		Skipped   *gateSkipRecord `json:"skipped,omitempty"`
	}{checksKey, commands, report.Passed, a.gateOutput, gateAffectedRecord(report.Affected), skipped}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runErr != nil || !report.Passed {
		kind := graph.GateFailed
		if merged {
			kind = graph.MergedGateFailed
		}
		return &agent.RunError{Failure: string(kind), Cause: runErr}
	}
	return nil
}

type gateEvents struct {
	engine    *Engine
	ctx       context.Context
	runID     int64
	delivered int
	err       error
	step      int
	at        time.Time
}

func (events *gateEvents) write(command gate.CommandResult) {
	events.delivered++
	if events.err != nil {
		return
	}
	payload, err := json.Marshal(command)
	if err == nil {
		err = events.engine.deps.Store.AppendEvent(events.ctx, events.runID, "tool_result", string(payload), events.engine.deps.Clock.Now())
	}
	events.err = err
}

func (events *gateEvents) observe(p gate.Progress) {
	if p.Result != nil {
		events.write(*p.Result)
		return
	}
	if events.step != p.Step {
		events.step, events.at = p.Step, events.engine.deps.Clock.Now()
	}
	progress := struct {
		Step     int    `json:"step"`
		Steps    int    `json:"steps"`
		Command  string `json:"command"`
		At       string `json:"at"`
		Packages int    `json:"packages"`
		Done     int    `json:"done"`
		Failed   int    `json:"failed"`
		Next     string `json:"next"`
	}{p.Step, p.Steps, strings.Join(p.Argv[:min(3, len(p.Argv))], " "), events.at.UTC().Format(time.RFC3339), p.Packages, p.Done, p.Failed, p.Next}
	payload, _ := json.Marshal(progress)
	// Progress is display-only; the next notification can retry the write.
	_ = events.engine.deps.Store.SetRunProgress(events.ctx, events.runID, string(payload))
}

// A command failure still returns the report the caller records; a load or selection error does not.
func (e *Engine) runGate(ctx context.Context, a *attemptState, path, commit string, compared []string, candidateGate bool, observe func(gate.Progress)) (report gate.Report, skipped *gateSkipRecord, err error) {
	definition, err := e.loadGate(ctx, commit)
	if err != nil {
		return gate.Report{}, nil, err
	}
	var opts gate.Options
	opts, skipped, err = e.gateOptions(ctx, a, definition, compared, candidateGate)
	if err != nil {
		return gate.Report{}, nil, err
	}
	opts.Observe = observe
	opts.Env = make(map[string]string)
	if a.budgetFile != "" {
		opts.Env["THEORA_BUDGET_FILE"] = a.budgetFile
	}
	if dir := e.runTemp(a.runID, "gate"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return gate.Report{}, nil, fmt.Errorf("create gate run temp: %w", err)
		}
		defer e.removeRunTemp(dir)
		for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
			opts.Env[key] = dir
		}
	}
	var commands [][]string
	if candidateGate {
		var basePath string
		commands, basePath, err = e.gateBaseCommands(ctx, a, &opts)
		if basePath != "" {
			defer func() {
				err = errors.Join(err, e.removeGateBase(ctx, basePath))
				if err != nil {
					report.Passed = false
				}
			}()
		}
		if err != nil {
			return gate.Report{}, nil, err
		}
	}
	prefix := len(commands)
	commands = append(commands, definition.Commands...)
	if candidateGate {
		commands = append(commands, a.task.Checks...)
	}
	report, err = e.deps.Gate.Run(ctx, path, commands, opts)
	if candidateGate && a.candidate != a.base {
		fileReport := report
		count := len(definition.Commands)
		if definition.UsesAffected() {
			prefix++
		}
		start := min(prefix, len(report.Commands))
		fileReport.Commands = report.Commands[start:min(start+count, len(report.Commands))]
		a.priorGate = &priorGate{runID: a.runID, base: a.base, candidate: a.candidate, report: fileReport}
	}
	return report, gateSkipped(skipped, report), err
}

func (e *Engine) gateOptions(ctx context.Context, a *attemptState, definition config.Gate, compared []string, candidateGate bool) (gate.Options, *gateSkipRecord, error) {
	opts := gate.Options{Timeout: time.Duration(definition.Timeout), Affected: definition.Affected}
	if !definition.UsesAffected() {
		return opts, nil, nil
	}
	base, target := a.base, a.candidate
	if len(compared) == 2 {
		base, target = compared[0], compared[1]
	}
	if candidateGate && a.candidate != a.base && a.priorGate != nil && a.priorGate.base == a.base && gateSkipDefinition(definition.Commands) {
		files, err := e.deps.Git.ChangedFiles(ctx, a.priorGate.candidate, a.candidate)
		if err != nil {
			return opts, nil, err
		}
		if _, eligible := gateSkipInput(*a.priorGate, a.base, files); !eligible {
			files, err = e.deps.Git.ChangedFiles(ctx, base, target)
			opts.ChangedFiles = files
			return opts, nil, err
		}
		data, err := e.deps.Git.FileAt(ctx, a.candidate, "go.mod")
		if err != nil {
			return opts, nil, err
		}
		if incremental, packages := gateSkipPlan(*a.priorGate, a.base, gateModule(data), files); incremental {
			opts.ChangedFiles, opts.Packages = files, packages
			record := &gateSkipRecord{GateRun: a.priorGate.runID, Diff: a.priorGate.candidate + ".." + a.candidate}
			command, _ := lastCompleteGoTest(a.priorGate.report)
			passed := passedGatePackages(command, gateModule(data))
			for _, pkg := range a.priorGate.report.Affected {
				if passed[pkg] {
					record.Packages = append(record.Packages, pkg)
				}
			}
			return opts, record, nil
		}
	}
	files, err := e.deps.Git.ChangedFiles(ctx, base, target)
	opts.ChangedFiles = files
	return opts, nil, err
}

func gateAffectedRecord(packages []string) any {
	if packages == nil {
		return nil
	}
	if len(packages) > 200 {
		return len(packages)
	}
	return packages
}

func (prior *reviewContinuation) apply(spec *agent.Spec) {
	if prior == nil {
		return
	}
	spec.Prior, spec.RoundMessage, spec.PriorTarget = prior.conversation, prior.message, prior.target
	spec.Continued = true
	spec.Limits.MaxTotalTokens -= prior.tokens
	spec.Limits.MaxRunDuration -= prior.duration
}

func (e *Engine) reviewNotes(ctx context.Context, a *attemptState) error {
	if a.reviewPrior == nil {
		return nil
	}
	if err := e.continuationNote(ctx, a, a.reviewPrior.runID); err != nil {
		return err
	}
	l := e.agentSpec(ctx, a, "reviewer").Limits
	if l.MaxTotalTokens <= 0 || l.MaxRunDuration <= 0 {
		return &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "limit"}
	}
	return nil
}

func (e *Engine) review(ctx context.Context, a *attemptState) error {
	stat, err := e.deps.Git.DiffStat(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	files, err := e.deps.Git.ChangedFiles(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	a.packet.CandidateCommit, a.packet.DiffStat = a.candidate, string(stat)
	a.packet.GateSummary, a.packet.ImplementerSummary = a.gateOutput, a.submit.Summary
	a.packet.PriorFindings, a.packet.Dispositions = a.findings, a.submit.Dispositions
	if len(a.findings) > 0 && len(a.packet.Dispositions) == 0 {
		a.packet.Dispositions = a.reviewDispositions
	}
	a.packet.Allowed, a.packet.Adjacent = a.task.Allowed, a.submit.Adjacent
	a.packet.OutsideAllowed = nil
	a.packet.OutsideTouches = nil
	for _, file := range files {
		if len(a.task.Allowed) > 0 && !graph.CoversPath(a.task.Allowed, file) {
			a.packet.OutsideAllowed = append(a.packet.OutsideAllowed, file)
		}
		if len(a.task.Touches) > 0 && !graph.TouchesOverlap([]string{file}, a.task.Touches) {
			a.packet.OutsideTouches = append(a.packet.OutsideTouches, file)
		}
	}
	if err := e.goalFixReview(ctx, a); err != nil {
		return err
	}
	result, err := e.agent(ctx, a, "reviewer")
	a.result = result.Review
	if err != nil {
		return err
	}
	if result.Review == nil {
		return &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	a.findings = result.Review.Findings
	if result.Review.Verdict == "changes_requested" {
		return &agent.RunError{Failure: string(graph.ReviewRejected)}
	}
	return nil
}
