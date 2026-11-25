package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

// ErrRestartInto requests a binary switch after Run has stopped its workers.
type ErrRestartInto struct{}

type buildOutcome struct{ err error }

type buildReady struct{ head string }

type buildJob struct {
	head   string
	cancel context.CancelFunc
	done   chan buildOutcome
}

func (e *ErrRestartInto) Error() string { return "restart into installed binary" }

// BuildRevision is set by the linker so replacing the executable cannot change a running process's identity.
var BuildRevision string

func BinaryRevision() string {
	if BuildRevision != "" {
		return BuildRevision
	}
	return embeddedRevision()
}

func embeddedRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			return setting.Value
		}
	}
	return ""
}

// Called under mu, before admitting new work, including while auth is paused.
func (e *Engine) checkRebuild(ctx context.Context) error {
	if e.deps.Switch != nil && !e.deps.Switch.BuildEnabled() {
		return nil
	}
	current, err := e.prepareBuild(ctx)
	if err != nil || e.deps.Switch != nil {
		return err
	}
	if !current || e.switching == nil {
		return nil
	}
	return e.switchAttempts(ctx)
}

// Hold one snapshot through cancellation so no checked implement can close or open capture while another worker is checked, or before Run.stop.
func (e *Engine) switchAttempts(ctx context.Context) error {
	e.stageMu.Lock()
	defer e.stageMu.Unlock()
	safe, err := e.canSwitchJobs(ctx)
	if err != nil || !safe {
		return err
	}
	e.CancelSwitch()
	return &ErrRestartInto{}
}

// LockSwitch keeps admission and stage changes still while a host checks every project.
func (e *Engine) LockSwitch() {
	e.mu.Lock()
	e.stageMu.Lock()
}

// CanSwitch requires LockSwitch; it does not cancel any work on an unsafe snapshot.
func (e *Engine) CanSwitch(ctx context.Context) (bool, error) {
	if e.stopping {
		return false, nil
	}
	if e.deps.Switch == nil || e.deps.Switch.BuildEnabled() {
		current, err := e.prepareBuild(ctx)
		if err != nil || !current {
			return false, err
		}
	}
	return e.canSwitchJobs(ctx)
}

func (e *Engine) canSwitchJobs(ctx context.Context) (bool, error) {
	waits, err := e.switchWaits(ctx)
	return err == nil && len(waits) == 0, err
}

// Called with mu and stageMu held so the reason and safety decision share one stage snapshot.
func (e *Engine) switchWaits(ctx context.Context) ([]workState, error) {
	var waits []workState
	if e.building != nil {
		waits = append(waits, workState{Stage: "build"})
	}
	for _, work := range e.background() {
		if work.Stage != "curate" && work.Stage != "check" {
			waits = append(waits, work)
		}
	}
	keys := make([]taskKey, 0, len(e.active))
	for key := range e.active {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].goal+"/"+keys[i].task < keys[j].goal+"/"+keys[j].task
	})
	for _, key := range keys {
		j := e.active[key]
		safe, err := e.canSwitchAttempt(ctx, j)
		if err != nil {
			return nil, err
		}
		if !safe {
			j.mu.Lock()
			waits = append(waits, workState{Task: key.goal + "/" + key.task, Stage: j.last.stage, Run: j.last.id})
			j.mu.Unlock()
		}
	}
	return waits, nil
}

// CancelSwitch requires LockSwitch; Leave joins workers after every project is marked.
func (e *Engine) CancelSwitch() {
	e.stopping = true
	e.closeChats()
	if e.check != nil {
		e.check.cancel()
	}
	for _, j := range e.active {
		j.mu.Lock()
		j.switching = true
		j.mu.Unlock()
		j.cancel()
	}
}

func (e *Engine) UnlockSwitch() {
	e.stageMu.Unlock()
	e.mu.Unlock()
}

func (e *Engine) collectBuild(ctx context.Context) error {
	if e.building == nil {
		return nil
	}
	select {
	case out := <-e.building.done:
		j := e.building
		e.building = nil
		j.cancel()
		if out.err != nil {
			e.stateRebuild("failed", j.head, out.err)
			return e.buildWarning(ctx, j.head, out.err)
		}
		if e.deps.Switch != nil {
			e.deps.Switch.Ready(j.head)
		} else {
			if e.switching == nil {
				e.switching = &buildReady{}
				close(e.switchPending)
				e.deps.Logger.Info("rebuild ready; waiting", "head", j.head, "runs", e.waitingRuns())
			}
			e.switching.head = j.head
		}
		e.stateRebuild("ready", j.head, nil)
	default:
	}
	return nil
}

func (e *Engine) readWorkersActive() bool {
	for _, work := range e.background() {
		if work.Stage != "curate" {
			return true
		}
	}
	return false
}

func (e *Engine) waitingRuns() []int64 {
	ids := make([]int64, 0, len(e.active)+2)
	for _, worker := range e.active {
		worker.mu.Lock()
		if worker.last.id != 0 {
			ids = append(ids, worker.last.id)
		}
		worker.mu.Unlock()
	}
	workers := e.backgroundWorkers()
	for _, worker := range workers {
		if worker == nil {
			continue
		}
		worker.mu.Lock()
		if worker.runID != 0 {
			ids = append(ids, worker.runID)
		}
		worker.mu.Unlock()
	}
	return ids
}

// A held stage, durable wait, or interruptible implement/checks/gate run can be replaced without losing recorded stage work.
func (e *Engine) canSwitchAttempt(ctx context.Context, j *job) (bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.held || j.answerWaiting {
		return true, nil
	}
	run := j.last
	if !run.open {
		return false, nil
	}
	return run.stage == "implement" || run.stage == "gate" || (run.stage == "review" && j.state != nil && j.state.checking), nil
}

// Workers read pending without taking the scheduler mutex.
func (e *Engine) pendingSwitch() bool {
	if e.deps.Switch != nil {
		return e.deps.Switch.Pending()
	}
	select {
	case <-e.switchPending:
		return true
	default:
		return false
	}
}

func (e *Engine) prepareBuild(ctx context.Context) (bool, error) {
	if err := e.collectBuild(ctx); err != nil {
		return false, err
	}
	if !e.retryReady("build") {
		return false, nil
	}
	if !e.buildChecked {
		if err := e.initRebuild(ctx); err != nil {
			e.retryLater("build")
			return false, e.buildWarning(ctx, e.state.BinaryRevision, err)
		}
	}
	return e.checkBuildHead(ctx)
}

func (e *Engine) checkBuildHead(ctx context.Context) (bool, error) {
	if !e.buildOn {
		return true, nil
	}
	if e.building != nil {
		return false, nil
	}
	head, ok, err := e.judgmentHead(ctx)
	if err != nil {
		e.retryLater("build")
		return false, e.buildWarning(ctx, head, err)
	}
	if !ok {
		return false, nil
	}
	if head == e.buildTried {
		return true, nil
	}
	// An unchanged head was already judged: its ancestry result is only needed to start a build.
	judged := head == e.buildHead
	var diverged bool
	if !judged {
		older, value, err := e.rejectOlderHead(ctx, head)
		if err != nil || older {
			return false, err
		}
		diverged = value
	}
	changed, err := e.unbuiltSwitch(ctx, head)
	if err != nil {
		e.retryLater("build")
		return false, e.buildWarning(ctx, head, err)
	}
	if changed && judged {
		older, value, err := e.rejectOlderHead(ctx, head)
		if err != nil || older {
			return false, err
		}
		diverged = value
	}
	e.buildHead = head
	if !changed {
		return true, nil
	}
	return e.startBuild(ctx, head, diverged)
}

// Completion can change without moving head; only build attempts consume a switch point.
func (e *Engine) unbuiltSwitch(ctx context.Context, head string) (bool, error) {
	unbuilt, err := e.unbuiltCommits(ctx, head)
	if err != nil {
		return false, err
	}
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return false, err
	}
	goals := make(map[string][]graph.Task)
	for _, task := range tasks {
		goals[task.GoalID] = append(goals[task.GoalID], task)
	}
	done := make(map[string]bool, len(goals))
	for id, part := range goals {
		done[id] = graph.GoalStatus(part) == "done"
	}
	for _, task := range tasks {
		if task.Status != graph.Done || task.Compare != "" || !unbuilt[task.MergedCommit] || !done[task.GoalID] || e.buildUnchanged[task.MergedCommit] {
			continue
		}
		changed, err := e.deps.Git.BuildChanged(ctx, e.buildTried, task.MergedCommit)
		if err != nil || changed {
			return changed, err
		}
		e.buildUnchanged[task.MergedCommit] = true
	}
	return false, nil
}

// One judged head has one batch commit set; it is read again only for another head.
func (e *Engine) unbuiltCommits(ctx context.Context, head string) (map[string]bool, error) {
	if e.buildCommits != nil && e.buildCommitsHead == head {
		return e.buildCommits, nil
	}
	commits, err := e.deps.Git.CommitsBetween(ctx, e.buildTried, head)
	if err != nil {
		return nil, err
	}
	unbuilt := make(map[string]bool, len(commits))
	for _, commit := range commits {
		unbuilt[commit] = true
	}
	e.buildCommits, e.buildCommitsHead = unbuilt, head
	return unbuilt, nil
}

func (e *Engine) judgmentHead(ctx context.Context) (string, bool, error) {
	head, err := e.goalHead(ctx, "")
	return head, head != "", err
}

func (e *Engine) rejectOlderHead(ctx context.Context, head string) (bool, bool, error) {
	if head == e.skippedHead {
		return true, false, nil
	}
	ok, err := e.deps.Git.IsAncestor(ctx, e.buildTried, head)
	if err != nil {
		e.retryLater("build")
		return true, false, e.buildWarning(ctx, head, err)
	}
	if ok {
		return false, false, nil
	}
	older, err := e.deps.Git.IsAncestor(ctx, head, e.buildTried)
	if err != nil {
		e.retryLater("build")
		return true, false, e.buildWarning(ctx, head, err)
	}
	if !older {
		return false, true, nil
	}
	e.skippedHead = head
	e.deps.Logger.Warn("rebuild skipped: head is not a descendant", "head", head, "revision", e.buildTried)
	return true, false, nil
}

func (e *Engine) startBuild(ctx context.Context, head string, diverged bool) (bool, error) {
	if diverged {
		e.deps.Logger.Info("rebuild from diverged revision", "head", head, "revision", e.buildTried)
	}
	e.buildTried, e.skippedHead = head, ""
	e.buildCommits, e.buildCommitsHead, e.buildUnchanged = nil, "", map[string]bool{}
	workCtx, cancel := context.WithCancel(ctx)
	j := &buildJob{head: head, cancel: cancel, done: make(chan buildOutcome, 1)}
	e.building = j
	e.stateRebuild("building", head, nil)
	go func() {
		defer cancel()
		j.done <- buildOutcome{err: e.buildBinary(workCtx, head)}
		e.Wake()
	}()
	return false, nil
}

func (e *Engine) initRebuild(ctx context.Context) error {
	initial := e.state.BinaryRevision
	exists := false
	var err error
	if initial != "" {
		exists, err = e.deps.Git.CommitExists(ctx, initial)
		if err != nil {
			return err
		}
	}
	if !exists {
		e.buildChecked = true
		e.deps.Logger.Info("automatic rebuild disabled: binary revision absent from project repository", "binary_revision", initial)
		return nil
	}
	if err := e.clearBuildFiles(); err != nil {
		return err
	}
	e.buildChecked, e.buildOn = true, true
	e.buildHead, e.buildTried = initial, initial
	e.buildCommits, e.buildCommitsHead, e.buildUnchanged = nil, "", map[string]bool{}
	e.stateMu.Lock()
	e.writeStateLocked()
	e.stateMu.Unlock()
	return nil
}

func (e *Engine) buildWarning(ctx context.Context, head string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	e.deps.Logger.Warn("automatic rebuild failed", "head", head, "error", err)
	return nil
}

func (e *Engine) clearBuildFiles() (err error) {
	if e.deps.BinaryPath == "" {
		return errors.New("binary path is required for automatic rebuild")
	}
	release, acquired, err := codex.TryLockFile(e.deps.BinaryPath + ".lock")
	if err != nil {
		return err
	}
	if !acquired {
		return errors.New("binary installation in progress")
	}
	defer func() { err = errors.Join(err, release()) }()
	return removeBuildFile(e.deps.BinaryPath + ".build")
}

func (e *Engine) buildBinary(ctx context.Context, head string) error {
	path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "build")
	if _, err := os.Lstat(path); err == nil {
		if err := e.deps.Git.CheckoutDetached(ctx, path, head); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	} else {
		if err := e.removeTaskTree(ctx, path, ""); err != nil {
			return err
		}
		if err := e.deps.Git.AddWorktree(ctx, path, "", head); err != nil {
			return err
		}
	}
	err := e.buildCommands(ctx, path, head)
	cleanup, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return e.publishBuild(cleanup, err)
}

func (e *Engine) buildCommands(ctx context.Context, path, head string) error {
	if !fullObjectID(head) {
		return errors.New("build head is not a full object id")
	}
	binary := e.deps.BinaryPath + ".build"
	buildCtx, cancel := e.deps.Clock.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	opts := gate.Options{Timeout: 10 * time.Minute}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	webDir := filepath.Join(path, "web")
	argv := []string{"go", "build", "-trimpath", "-o", binary, "-ldflags", "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision=" + head + ` -X "github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=` + root + `"`, "./cmd/theora"}
	steps := []struct {
		dir  string
		argv []string
	}{
		{webDir, []string{"npm", "ci", "--prefer-offline", "--no-audit", "--no-fund"}},
		{webDir, []string{"npm", "run", "build"}},
		{path, argv},
		{path, []string{binary, "version"}},
	}
	for _, step := range steps {
		result, err := e.deps.BuildCommand(buildCtx, step.dir, step.argv, opts)
		if err != nil {
			return err
		}
		if result.ExitCode != 0 {
			return fmt.Errorf("%s exited %d", step.argv[0], result.ExitCode)
		}
		if step.argv[0] == binary && !strings.Contains(string(result.Stdout), head) {
			return errors.New("built binary version does not contain build head")
		}
	}
	return buildCtx.Err()
}

func (e *Engine) publishBuild(ctx context.Context, buildErr error) (err error) {
	binary := e.deps.BinaryPath
	release, err := codex.LockFile(ctx, binary+".lock")
	if err != nil {
		return errors.Join(buildErr, err)
	}
	defer func() { err = errors.Join(err, release()) }()
	if buildErr == nil {
		buildErr = fileio.Rename(binary+".build", binary+".new")
	}
	if buildErr != nil {
		return errors.Join(buildErr, removeBuildFile(binary+".build"))
	}
	return nil
}

func removeBuildFile(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func fullObjectID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, c := range value {
		if c < '0' || (c > '9' && c < 'a') || c > 'f' {
			return false
		}
	}
	return true
}
