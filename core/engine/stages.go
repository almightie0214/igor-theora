package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) taskPacket(ctx context.Context, a *attemptState) error {
	goal, err := e.deps.Store.Goal(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	a.packet.GoalTitle, a.packet.GoalSpec, a.packet.GoalDesign = goal.Title, goal.Spec, goal.Design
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
	a.packet.GateCommands = definition.CommandArgvs()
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
		if a.task.ID == "goal-review" && edge.SourceGoal() == a.task.GoalID {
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
	return e.goalFixInput(ctx, a)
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
	spec := e.agentSpecWith(ctx, a, role, e.attemptSettings(ctx, a))
	if role == "implementer" {
		applyRunTurnSpec(a, &spec)
	}
	return spec
}

func applyRunTurnSpec(a *attemptState, spec *agent.Spec) {
	if a.runTurn == nil || !a.runTurn.firstInJob {
		return
	}
	var parts []string
	if a.runTurn.entry == "continue" && a.conversation != nil {
		if a.runTurn.sourceRound == a.round {
			spec.RoundInPrior = true
		}
		parts = append(parts, fmt.Sprintf("직전 요청이 끊겼다(%s). worktree는 그대로다. 앞 run의 lane과 백그라운드 검사는 끝났으니 필요하면 다시 시작하라. 이어서 진행하라.", a.runTurn.reason))
	}
	if len(a.runTurn.headFiles) > 0 {
		parts = append(parts, "# Files differing from HEAD\n이 worktree에서 HEAD와 다른 파일이다. 앞 run이 남긴 변경이나 진행 중인 merge가 여기에 보인다.\n"+strings.Join(a.runTurn.headFiles, "\n"))
	}
	spec.ResumeNote = strings.Join(parts, "\n\n")
}

func (e *Engine) agentSpecWith(ctx context.Context, a *attemptState, role string, s Settings) agent.Spec {
	spec := e.roleSpec(ctx, a, role, s)
	if (role == "implementer" || role == "reviewer") && a.stage != "design_review" {
		spec.MCPServers, spec.MCPInvalid = e.runMCPServers()
		spec.MCPScope = agent.MCPScope{Worktree: a.worktree, Required: "{worktree}", ReadOnly: true}
	}
	writer := role == "implementer" || a.stage == "curate"
	if role == "reviewer" {
		spec.Lessons = e.reviewerLessons(ctx, a)
		spec.DiffBases = a.diffBases
		if a.stage != "design_review" {
			spec.ReviewScope = reviewScope(a.task.Allowed, a.reviewFiles)
		}
		reviewAssetSpec(a, &spec)
		if spec.Prior != nil && a.packet.Decisions != "" {
			spec.RoundMessage += fmt.Sprintf("\n# Decisions\n\n현재 attempt: %d. 다른 attempt의 기록은 이력이다.\n\n%s", a.task.Attempt, a.packet.Decisions)
		}
	} else if writer {
		if role == "implementer" {
			e.bindTaskInputs(&spec, a.runID)
			e.bindRunChecks(&spec, a.task, a.worktree, a.base, a.runID, a.runID, false)
			e.bindAssets(ctx, &spec, a, 0)
			e.bindDecision(&spec, a, a.runID, false)
			e.bindLanes(&spec, a, s)
			spec.Lessons = a.lessons
			fillAllowed(&spec, a.task.Allowed)
			spec.SubmitNotice = func(ctx context.Context, submit agent.Submit) (string, error) { return e.submitNotice(ctx, a, submit) }
			implementAssetSpec(a, &spec)
		}
		spec.Prior, spec.RoundMessage, spec.PriorTarget = a.conversation, a.feedback, a.priorTarget
	}
	if role == "reviewer" && a.conflictTree != nil && a.conflictTree.Next.PreviousBase != a.conflictTree.Next.Base {
		next := a.conflictTree.Next
		note := fmt.Sprintf("이 후보는 통합 head `%s`를 병합한 뒤의 것이며 round %d은 충돌 해소였다", next.Base, a.conflictTree.Round+1)
		spec.Packet = strings.Replace(spec.Packet, "# Repository\n", "# Repository\n"+note+"\n", 1)
		spec.Packet += "\n# Conflict files\n" + strings.Join(next.Files, "\n")
	}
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

// Scope is review evidence, not permission to edit files outside allowed paths.
func reviewScope(allowed, files []string) func(string) (bool, error) {
	paths := append(append([]string(nil), allowed...), files...)
	return func(file string) (bool, error) {
		if !graph.RelativePrefix(file) {
			return false, fmt.Errorf("finding file %q must be a repository-relative path without .. or a drive letter", file)
		}
		return graph.CoversPath(paths, file), nil
	}
}

func agentModel(s Settings, role string) Role {
	model := s.Roles.Implementer
	if selected, ok := (map[string]Role{"advisor": s.Roles.Reviewer, "cause": s.Roles.Reviewer, "reviewer": s.Roles.Reviewer, "retro": s.Roles.Retro, "checker": s.Roles.Checker, "librarian": s.Roles.Librarian})[role]; ok {
		model = selected
	}
	return model
}

func (e *Engine) agent(ctx context.Context, a *attemptState, role string) (agent.Result, error) {
	spec := e.agentSpec(ctx, a, role)
	if err := e.checkGoalSpecSize(a, spec); err != nil {
		return agent.Result{}, err
	}
	if role == "implementer" {
		basis, err := e.priorCache(ctx, a)
		if err != nil {
			return agent.Result{}, err
		}
		spec.PriorCache = basis
	}
	if role == "reviewer" {
		return e.runCLIReadOnly(ctx, spec, a.runID, a.candidate, "")
	}
	return e.runAdvised(ctx, a, spec)
}

func (e *Engine) implement(ctx context.Context, a *attemptState) error {
	if err := e.goalFixInput(ctx, a); err != nil {
		return err
	}
	if err := e.moveConflictTree(ctx, a); err != nil {
		return err
	}
	if a.capturedHead == "" {
		if err := e.moveMergedTree(ctx, a); err != nil {
			return err
		}
	}
	// A conflict move that finished the merge needs no model turn; capture adopts its head.
	if a.capturedHead != "" {
		return nil
	}
	e.recordRunTree(ctx, a)
	result, err := e.agent(ctx, a, implementRole(a.task.GoalID))
	return e.finishImplement(ctx, a, result, err)
}

func (e *Engine) recordRunTree(ctx context.Context, a *attemptState) {
	if a.runTurn != nil {
		a.runTurn.headFiles = nil
	}
	head, err := e.treeHead(ctx, a.worktree)
	if err != nil {
		e.deps.Logger.Warn("run tree head unavailable", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "error", err)
		return
	}
	tree, files, err := e.deps.Git.SubmitTree(ctx, a.worktree, head)
	if err != nil {
		e.deps.Logger.Warn("run tree unavailable", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "error", err)
		return
	}
	if tree == "" {
		return
	}
	if a.runTurn != nil && a.runTurn.firstInJob {
		a.runTurn.headFiles = files
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"run_tree": map[string]string{"start_tree": tree}}); err != nil {
		e.deps.Logger.Warn("run tree note failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "error", err)
	}
}

func (e *Engine) finishImplement(ctx context.Context, a *attemptState, result agent.Result, err error) error {
	if laneErr := laneRecordError(a); laneErr != nil {
		err = &agent.RunError{Failure: string(graph.InternalError), Cause: errors.Join(laneErr, err)}
	}
	a.conversation = &result.Conversation
	if result.Submit != nil {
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

func (e *Engine) captureCandidate(ctx context.Context, a *attemptState) error {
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
	if errors.Is(err, gitops.ErrNothingToCommit) {
		commit, err = e.treeHead(ctx, a.worktree)
	}
	if err != nil {
		return err
	}
	return e.acceptCaptureHead(ctx, a, commit)
}

func (e *Engine) gateAbsent(ctx context.Context, commit string) (bool, error) {
	_, err := e.deps.Git.FileAt(ctx, commit, "theora.gate.json")
	if errors.Is(err, gitops.ErrFileNotFound) {
		return true, nil
	}
	return false, err
}

// Parsing errors are deferred to the project gate; I/O failures still stop a caller that needs the definition.
type gateDefinitionError struct{ error }

func (err *gateDefinitionError) Unwrap() error { return err.error }

func (e *Engine) loadGate(ctx context.Context, commit string) (config.Gate, error) {
	data, err := e.deps.Git.FileAt(ctx, commit, "theora.gate.json")
	if err != nil {
		return config.Gate{}, fmt.Errorf("read theora.gate.json at %s: %w", commit, err)
	}
	definition, err := config.ParseGate(data)
	if err != nil {
		return config.Gate{}, &gateDefinitionError{fmt.Errorf("parse theora.gate.json at %s: %w", commit, err)}
	}
	return definition, nil
}

func (e *Engine) gate(ctx context.Context, a *attemptState, path, commit string, merged bool, compared ...string) error {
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
		skippedText = fmt.Sprintf("reused gate run %d (%s)\n", skipped.GateRun, skipped.Diff)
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
		ChecksKey    string             `json:"checks_key,omitempty"`
		Commands     []commandRecord    `json:"commands"`
		Passed       bool               `json:"passed"`
		Output       string             `json:"output"`
		Affected     any                `json:"affected,omitempty"`
		Skipped      *gateSkipRecord    `json:"skipped,omitempty"`
		FailureItems []gate.FailureItem `json:"failure_items,omitempty"`
	}{checksKey, commandRecords(report.Commands), report.Passed, a.gateOutput, gateAffectedRecord(report.Affected), skipped, gate.FailureItems(report)}
	if ctx.Err() != nil {
		return e.stageStop(a, report, ctx.Err())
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

// A command a person stopped ends its stage as stopped_check, so the round keeps where it stopped. A switch,
// a restart or engine shutdown keeps the existing interrupted path.
func (e *Engine) stageStop(a *attemptState, report gate.Report, cause error) error {
	if !e.humanStop(a.job) {
		return cause
	}
	a.stopped = gate.StoppedPosition(report)
	return &agent.RunError{Failure: string(graph.StoppedCheck), Cause: cause}
}

// humanStop is the same judgement stopTasks makes before cancelling: a person's stop, not a restart.
func (e *Engine) humanStop(j *job) bool {
	if j == nil {
		return false
	}
	e.stageMu.Lock()
	defer e.stageMu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.userStop && !j.restartStop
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

func (e *Engine) reviewPacket(ctx context.Context, a *attemptState) error {
	if _, err := e.reviewAssetSnapshot(a); err != nil {
		return err
	}
	stat, err := e.deps.Git.DiffStat(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	files, err := e.deps.Git.ChangedFiles(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	a.reviewFiles = append([]string(nil), files...)
	if err := e.reviewDecisions(ctx, a); err != nil {
		return err
	}
	a.packet.AssetManifest = a.assetManifest
	a.packet.CandidateCommit, a.packet.DiffStat = a.candidate, string(stat)
	a.packet.ChecksSummary, a.packet.ImplementerSummary = checkSummary(a.checks), a.submit.Summary
	a.packet.ImplementerChecks, a.diffBases, err = e.implementerChecks(ctx, a)
	if err != nil {
		return err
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
	return e.goalFixReview(ctx, a)
}

func (e *Engine) review(ctx context.Context, a *attemptState) error {
	if err := e.reviewPacket(ctx, a); err != nil {
		return err
	}
	if err := e.reviewPriorPacket(ctx, a); err != nil {
		return err
	}
	defer func() { a.packet.PriorFindings, a.packet.Dispositions = nil, nil }()
	result, err := e.agent(ctx, a, "reviewer")
	err = e.guardReviewTree(ctx, a, result, err)
	a.result = result.Review
	if err != nil {
		return err
	}
	if result.Review == nil {
		return &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if _, err := e.reviewAssetSnapshot(a); err != nil {
		return err
	}
	a.findings = result.Review.Findings
	if result.Review.Verdict == "changes_requested" {
		return &agent.RunError{Failure: string(graph.ReviewRejected)}
	}
	return nil
}
