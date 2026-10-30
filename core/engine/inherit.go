package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// inheritSkip means prepare should warn and create a fresh worktree.
type inheritSkip struct{ reason string }

func (e inheritSkip) Error() string { return e.reason }

type moveNote struct {
	From       int      `json:"from"`
	To         int      `json:"to"`
	FromBranch string   `json:"from_branch"`
	ToBranch   string   `json:"to_branch"`
	Commit     string   `json:"commit"`
	Tree       string   `json:"tree,omitempty"`
	Operations []string `json:"operations,omitempty"`
	Base       string   `json:"base,omitempty"`
	JournalRun int64    `json:"journal_run"`
}

func (e *Engine) prepare(ctx context.Context, a *attemptState) error {
	if err := e.history(ctx, a); err != nil {
		return err
	}
	adopted, err := e.adoptTree(ctx, a)
	if err != nil {
		return err
	}
	if !adopted {
		if err := e.freshTree(ctx, a); err != nil {
			return err
		}
	}
	// Lessons for every round of this attempt come from this base.
	a.packetBase = a.base
	if err := e.taskPacket(ctx, a); err != nil {
		return err
	}
	return e.selectRelevant(ctx, a)
}

func (e *Engine) freshTree(ctx context.Context, a *attemptState) error {
	if err := e.removePriorTrees(ctx, a.task); err != nil {
		return err
	}
	var base, head string
	var err error
	if a.task.Reverts != "" {
		base, head, err = e.revertStart(ctx, a.task.Reverts)
	} else {
		base, err = e.attemptHead(ctx, a)
		head = base
	}
	if err != nil {
		return err
	}
	a.base = base
	a.result = map[string]string{"base_commit": base, "head_commit": head}
	note := prepareTreeNote{Kind: "fresh", State: taskGitState{Path: a.worktree, Branch: a.branch, Head: head}, Base: base, Journal: a.runID}
	if err := e.writeNote(ctx, a.runID, map[string]any{"task_git_prepare": note}); err != nil {
		return err
	}
	if err := e.deps.Git.AddWorktree(ctx, a.worktree, a.branch, head); err != nil {
		return err
	}
	a.gitExpected = &note.State
	if err := e.verifyTaskGit(ctx, a, a.gitExpected, a.runID); err != nil {
		return err
	}
	return e.recordTaskGit(ctx, a)
}

func (e *Engine) adoptTree(ctx context.Context, a *attemptState) (bool, error) {
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return false, err
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return false, err
	}
	move, skipped, err := e.openMove(ctx, a, runs)
	if err != nil {
		return false, err
	}
	if move != nil {
		if err := e.closeJournals(ctx, a, skipped, "abandoned"); err != nil {
			return false, err
		}
		return e.completeMove(ctx, a, repo, runs, *move)
	}
	source, err := e.inheritSource(ctx, a, repo, runs)
	if err != nil || source == nil {
		return false, err
	}
	prepared := false
	if source.attempt == a.task.Attempt {
		note, err := e.pendingPrepareTree(ctx, a, runs, source.attempt)
		if err != nil {
			return false, err
		}
		if note != nil {
			fresh, err := e.continuePrepareTree(ctx, a, repo, runs, source, note)
			if err != nil || fresh {
				return fresh, err
			}
			prepared = true
		}
	}
	return e.adoptSource(ctx, a, repo, runs, source, prepared)
}

func (e *Engine) adoptSource(ctx context.Context, a *attemptState, repo Git, runs []store.Run, source *treeSource, prepared bool) (bool, error) {
	if !prepared {
		if err := e.cleanAdoptSource(ctx, a, repo, source, runs); err != nil {
			return false, err
		}
	}
	if reason := e.sourceReady(ctx, repo, *source); reason != "" {
		e.warnInherit(a, reason)
		if reason != "nothing to keep" {
			if err := e.markSourceChanged(ctx, a, *source, reason); err != nil {
				return false, err
			}
			if source.attempt == a.task.Attempt {
				a.gitChanged = true
				return false, fmt.Errorf("task git state changed: %s", source.path)
			}
		}
		return false, nil
	}
	if source.attempt == a.task.Attempt {
		return e.adoptInPlace(ctx, a, repo, runs, *source)
	}
	note, err := e.startMove(ctx, a, *source)
	if err != nil {
		return false, err
	}
	return e.completeMove(ctx, a, repo, runs, note)
}

type treeSource struct {
	attempt      int
	path, branch string
	commit, base string
	latestRun    int64
}

func (e *Engine) inheritSource(ctx context.Context, a *attemptState, repo Git, runs []store.Run) (*treeSource, error) {
	bad, err := e.changedTaskAttempts(ctx, runs)
	if err != nil {
		return nil, err
	}
	heads := map[int]string{}
	if err := e.inspectTaskSources(ctx, a, runs, bad, heads); err != nil {
		return nil, err
	}
	if bad[a.task.Attempt] {
		a.gitChanged = true
		return nil, fmt.Errorf("task git state changed: %s", a.worktree)
	}
	if source, ok := e.ownedSource(ctx, repo, a.task, a.task.Attempt, runs, a.runID, heads); ok {
		return source, nil
	}
	best := e.bestTaskSource(ctx, a, repo, runs, bad, heads)
	if best == nil {
		return nil, nil
	}
	for attempt, seen := range attemptNumbers(runs, a.task.Attempt) {
		if !seen || attempt == best.attempt || attempt == a.task.Attempt || bad[attempt] {
			continue
		}
		source, ok := e.ownedSource(ctx, repo, a.task, attempt, runs, a.runID, heads)
		if ok {
			if err := e.dropSource(ctx, a.task, *source); err != nil {
				return nil, err
			}
		}
	}
	return best, nil
}

func (e *Engine) bestTaskSource(ctx context.Context, a *attemptState, repo Git, runs []store.Run, bad map[int]bool, heads map[int]string) *treeSource {
	var best *treeSource
	for attempt, seen := range attemptNumbers(runs, a.task.Attempt) {
		if attempt == a.task.Attempt || !seen || bad[attempt] {
			continue
		}
		source, ok := e.ownedSource(ctx, repo, a.task, attempt, runs, a.runID, heads)
		if !ok {
			continue
		}
		if best == nil || source.latestRun > best.latestRun {
			best = source
		}
	}
	return best
}

func attemptNumbers(runs []store.Run, current int) map[int]bool {
	seen := map[int]bool{current: true}
	for _, run := range runs {
		if run.Stage != "maestro" && run.Attempt > 0 {
			seen[run.Attempt] = true
		}
	}
	return seen
}

func (e *Engine) ownedSource(ctx context.Context, repo Git, task graph.Task, attempt int, runs []store.Run, skip int64, heads map[int]string) (*treeSource, bool) {
	path, branch := e.taskTree(task, attempt)
	if !repo.Confirmed(ctx, path, branch) {
		return nil, false
	}
	_, base := recordedCommit(runs, attempt, skip)
	commit, ok := heads[attempt]
	if !ok {
		return nil, false
	}
	latest := int64(0)
	for _, run := range runs {
		if run.Attempt == attempt && run.ID > latest {
			latest = run.ID
		}
	}
	return &treeSource{attempt: attempt, path: path, branch: branch, commit: commit, base: base, latestRun: latest}, true
}

func recordedCommit(runs []store.Run, attempt int, skip int64) (commit, base string) {
	base = latestBase(runs, attempt, skip)
	var best int64
	for _, run := range runs {
		if run.ID == skip || run.Attempt != attempt || run.Stage == "maestro" || run.ID < best {
			continue
		}
		found, ok := recordedOnRun(run)
		if !ok {
			continue
		}
		best, commit = run.ID, found
	}
	if commit == "" {
		commit = base
	}
	return commit, base
}

func recordedOnRun(run store.Run) (string, bool) {
	var result attemptRunResult
	if json.Unmarshal([]byte(run.Result), &result) == nil && result.AfterAbort != nil {
		return result.AfterAbort.Candidate, true
	}
	if next := conflictContinue(run); next != nil {
		return next.PreviousCandidate, true
	}
	var value struct {
		Base      string `json:"base_commit"`
		Head      string `json:"head_commit"`
		Candidate string `json:"candidate_commit"`
		Continue  struct {
			Candidate string `json:"candidate"`
		} `json:"continue"`
		Inherited struct {
			Head string `json:"head"`
		} `json:"inherited"`
	}
	if json.Unmarshal([]byte(run.Result), &value) != nil {
		return "", false
	}
	switch run.Stage {
	case "capture":
		if value.Candidate != "" {
			return value.Candidate, true
		}
		if run.CandidateCommit != "" {
			return run.CandidateCommit, true
		}
	case "implement":
		return run.CandidateCommit, run.CandidateCommit != ""
	case "merge":
		if value.Continue.Candidate != "" {
			return value.Continue.Candidate, true
		}
	case "prepare":
		return firstRecordedHead(value.Head, value.Inherited.Head, value.Base, run.BaseCommit)
	}
	return "", false
}

func firstRecordedHead(heads ...string) (string, bool) {
	for _, head := range heads {
		if head != "" {
			return head, true
		}
	}
	return "", false
}

func latestBase(runs []store.Run, attempt int, skip int64) string {
	var best int64
	base := ""
	for _, run := range runs {
		if run.ID == skip || run.Attempt != attempt || run.Stage == "maestro" || integrationGate(run) {
			continue
		}
		var value struct {
			Base       string      `json:"base_commit"`
			Continue   *mergedNext `json:"continue"`
			AfterAbort *mergedNext `json:"after_abort"`
			Synced     *syncedTree `json:"synced"`
		}
		_ = json.Unmarshal([]byte(run.Result), &value)
		found := value.Base
		if value.Synced != nil {
			found = value.Synced.Base
		}
		if mergeContinue(run) != nil || conflictContinue(run) != nil {
			found = value.Continue.Base
		}
		if value.AfterAbort != nil {
			found = value.AfterAbort.Base
		}
		if found == "" {
			found = run.BaseCommit
		}
		if found != "" && run.ID >= best {
			best, base = run.ID, found
		}
	}
	return base
}

func (e *Engine) recordedSourceState(a *attemptState, runs []store.Run, attempt int) (*taskGitState, int64) {
	path, branch := e.taskTree(a.task, attempt)
	head, _ := recordedCommit(runs, attempt, a.runID)
	state := &taskGitState{Path: path, Branch: branch, Head: head}
	var id int64
	for _, run := range runs {
		if run.Attempt != attempt || run.ID == a.runID || run.Stage == "maestro" {
			continue
		}
		if run.ID > id {
			id = run.ID
		}
		if next := conflictContinue(run); next != nil && run.Stage == "capture" && next.Kind == "conflict" {
			state.Operations = []string{"MERGE_HEAD=" + next.Base}
		} else if run.Stage == "capture" && run.Status == "succeeded" {
			state.Operations = nil
		}
	}
	return state, id
}

func (e *Engine) dropSource(ctx context.Context, task graph.Task, source treeSource) error {
	if err := e.deps.Git.RemoveWorktree(ctx, source.path, source.branch); err != nil {
		return err
	}
	return os.RemoveAll(e.attemptOutputs(task, source.attempt))
}

func (e *Engine) adoptInPlace(ctx context.Context, a *attemptState, repo Git, runs []store.Run, source treeSource) (bool, error) {
	tree, _, err := repo.SubmitTree(ctx, source.path, source.commit)
	if err != nil {
		return false, err
	}
	intent := prepareTreeNote{Kind: "adopt", State: taskGitState{Path: source.path, Branch: source.branch, Head: source.commit}, Tree: tree, Base: source.base, Journal: a.runID}
	if err := e.writeNote(ctx, a.runID, map[string]any{"task_git_prepare": intent}); err != nil {
		return false, err
	}
	if err := carryDirty(ctx, repo, source.path, a.task.GoalID, a.task.ID, source.attempt); err != nil {
		return false, err
	}
	note, err := e.mergeIfMoved(ctx, repo, a, source.path, source.base, intent.Journal)
	if err != nil {
		if skip, ok := err.(inheritSkip); ok {
			e.warnInherit(a, skip.reason)
			return false, nil
		}
		return false, err
	}
	actual, err := e.prepareActualState(ctx, a, intent)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, e.markTaskGit(ctx, a, a.runID, &intent.State, actual, err)
	}
	a.gitExpected = &taskGitState{Path: a.worktree, Branch: a.branch, Head: actual.Head, Operations: actual.Operations}
	return e.finishAdopt(ctx, a, repo, runs, source.attempt, note)
}

func (e *Engine) finishAdopt(ctx context.Context, a *attemptState, repo Git, runs []store.Run, from int, note *headSyncNote) (bool, error) {
	incorporated := note.From
	if note.Outcome == "merged" {
		incorporated = note.To
	}
	if incorporated == "" {
		return false, errors.New("incorporated head missing")
	}
	if e.afterSelectedHead != nil {
		e.afterSelectedHead(ctx, incorporated)
	}
	if a.gitExpected == nil {
		return false, errors.New("adopted task git expectation missing")
	}
	treeHead := a.gitExpected.Head
	if err := e.verifyTaskGit(ctx, a, a.gitExpected, a.runID); err != nil {
		return false, err
	}
	if err := e.recordTaskGit(ctx, a); err != nil {
		return false, err
	}
	a.base = incorporated
	conv, continued, talkID := e.bindTalk(ctx, a, runs, from, treeHead, note)
	a.conversation = conv
	a.outputOnly = continued
	inherited := map[string]any{
		"attempt":      from,
		"head":         treeHead,
		"conversation": talkID,
	}
	if packetBase := conversationBase(conv); packetBase != "" {
		inherited["packet_base"] = packetBase
	}
	a.result = map[string]any{"base_commit": a.base, "inherited": inherited}
	return true, nil
}

func (e *Engine) bindTalk(ctx context.Context, a *attemptState, runs []store.Run, from int, head string, note *headSyncNote) (*agent.Conversation, bool, int64) {
	kind, budget := sourceFailure(runs, from)
	if a.packet.Previous != nil && a.packet.Previous.Failure != "" {
		kind = graph.Failure(a.packet.Previous.Failure)
	}
	if a.modelTurn != nil || !keepsTalk(kind, budget) {
		e.markInheritedPacket(a, head, note)
		return nil, false, 0
	}
	conv, talkID, err := e.loadTalk(ctx, runs, from)
	if err != nil {
		e.deps.Logger.Warn("inherit conversation unavailable", "task", a.task.GoalID+"/"+a.task.ID, "attempt", a.task.Attempt, "reason", err.Error())
		e.markInheritedPacket(a, head, note)
		return nil, false, 0
	}
	gate, findings := "", []agent.Finding(nil)
	if a.packet.Previous != nil {
		gate, findings = a.packet.Previous.GateOutput, a.packet.Previous.Findings
	}
	a.feedback = attemptNotice(a.task.Attempt, string(kind), head, a.base, *note, gate, findings)
	if op := a.packet.Operator; op != nil && strings.HasPrefix(op.Answer, "retry — ") {
		a.feedback += "\n\n# Operator\n\n" + op.Answer
	}
	return conv, true, talkID
}

func (e *Engine) markInheritedPacket(a *attemptState, head string, note *headSyncNote) {
	if a.packet.Previous == nil {
		a.packet.Previous = &agent.PreviousAttempt{}
	}
	a.packet.Previous.SalvagePatch = ""
	a.packet.Previous.InheritedWorktree = fmt.Sprintf("yes (HEAD %s, base %s)", shortID(head), shortID(a.base))
	if text := headSyncText(*note); text != "" {
		a.packet.Previous.InheritedWorktree += " " + text
	}
}

func keepsTalk(kind graph.Failure, budget string) bool {
	switch kind {
	case graph.MergedGateFailed, graph.MergeRaced:
		return true
	case graph.BudgetExhausted:
		return budget == "limit"
	default:
		return false
	}
}

func sourceFailure(runs []store.Run, attempt int) (graph.Failure, string) {
	var kind graph.Failure
	budget := ""
	for _, run := range runs {
		if run.Attempt != attempt || run.Stage == "maestro" || run.Failure == "" {
			continue
		}
		if run.Failure == graph.Interrupted || run.Failure == graph.ProviderUnavailable || run.Failure == graph.ProviderRejected || run.Failure == graph.NeedsInput {
			continue
		}
		kind = run.Failure
		if run.Failure == graph.BudgetExhausted {
			var value struct {
				Budget string `json:"budget"`
			}
			_ = json.Unmarshal([]byte(run.Result), &value)
			budget = value.Budget
		}
	}
	return kind, budget
}

func (e *Engine) loadTalk(ctx context.Context, runs []store.Run, attempt int) (*agent.Conversation, int64, error) {
	bases := attemptBases(runs, attempt)
	var last error
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Attempt != attempt || run.Stage != "implement" {
			continue
		}
		conversation, err := talkFromRun(ctx, e, run.ID, bases)
		if err != nil {
			last = err
			continue
		}
		return conversation, run.ID, nil
	}
	if last == nil {
		last = errors.New("implement request missing")
	}
	return nil, 0, last
}

func talkFromRun(ctx context.Context, e *Engine, runID int64, bases []string) (*agent.Conversation, error) {
	events, err := e.deps.Store.Events(ctx, runID)
	if err != nil {
		return nil, err
	}
	conversation, found, err := conversationFromEvents(events)
	if err != nil {
		return nil, err
	}
	if !found || conversation == nil || len(conversation.Items) == 0 {
		return nil, errors.New("implement request missing")
	}
	item := conversation.Items[0]
	valid := item.Kind == "message" && item.Role == "user" && strings.HasPrefix(item.Text, "# Goal\n")
	if !valid || !packetNamesBase(item.Text, bases) {
		return nil, errors.New("invalid implement packet")
	}
	return conversation, nil
}

func attemptBases(runs []store.Run, attempt int) []string {
	_, base := recordedCommit(runs, attempt, 0)
	bases := []string{base}
	for _, run := range runs {
		if run.Attempt != attempt {
			continue
		}
		var value struct {
			Base      string `json:"base_commit"`
			Inherited struct {
				PacketBase string `json:"packet_base"`
			} `json:"inherited"`
		}
		if json.Unmarshal([]byte(run.Result), &value) != nil {
			continue
		}
		bases = append(bases, value.Base, value.Inherited.PacketBase, run.BaseCommit)
	}
	return bases
}

func packetNamesBase(text string, bases []string) bool {
	for _, base := range bases {
		if base != "" && strings.Contains(text, "\nbase_commit: "+base+"\n") {
			return true
		}
	}
	return false
}

func conversationBase(conv *agent.Conversation) string {
	if conv == nil || len(conv.Items) == 0 {
		return ""
	}
	const key = "\nbase_commit: "
	text := conv.Items[0].Text
	at := strings.Index(text, key)
	if at < 0 {
		return ""
	}
	rest := text[at+len(key):]
	end := strings.IndexByte(rest, '\n')
	if end < 0 {
		return strings.TrimSpace(rest)
	}
	return strings.TrimSpace(rest[:end])
}

func (e *Engine) warnInherit(a *attemptState, reason string) {
	e.deps.Logger.Warn("inherit skipped", "task", a.task.GoalID+"/"+a.task.ID, "attempt", a.task.Attempt, "reason", reason)
}

func attemptNotice(n int, failure, head, base string, note headSyncNote, gateOutput string, findings []agent.Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Attempt %d\n\n앞 attempt가 `%s`로 끝났다. 엔진이 그 worktree를 이어받았다 (HEAD `%s`, base `%s`). `git status`·`git diff %s`로 확인하고 계속하라.",
		n, failure, shortID(head), shortID(base), base)
	if text := headSyncText(note); text != "" {
		b.WriteString(" " + text)
	}
	if gateOutput != "" {
		b.WriteString("\n\n# Gate output\n\n" + gateOutput)
	}
	if len(findings) > 0 {
		b.WriteString("\n\n# Previous findings\n\n")
		for i, finding := range findings {
			data, _ := json.Marshal(finding)
			fmt.Fprintf(&b, "%d. %s\n", i+1, data)
		}
	}
	return b.String()
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func (e *Engine) treeHead(ctx context.Context, worktree string) (string, error) {
	repo, err := e.repo(ctx, e.deps.Branch)
	if err != nil {
		return "", err
	}
	return repo.WorktreeHead(ctx, worktree)
}
