package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
)

// ErrRestartInto requests a binary switch after Run has stopped its workers.
type ErrRestartInto struct{ Binary string }

type buildOutcome struct {
	binary string
	err    error
}

const rebuildWaitCap = 3 * time.Minute

type buildReady struct {
	binary, head string
	since        time.Time
}

type buildJob struct {
	head   string
	cancel context.CancelFunc
	done   chan buildOutcome
}

func (e *ErrRestartInto) Error() string { return "restart into " + e.Binary }

// A sibling <executable>.revision file wins when its recorded size and mtime match the executable; otherwise the embedded VCS revision is used.
func BinaryRevision() string {
	if head, ok := revisionBesideExecutable(); ok {
		return head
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

func revisionBesideExecutable() (string, bool) {
	path, err := os.Executable()
	if err != nil {
		return "", false
	}
	return BinaryRevisionOf(path)
}

// Reads a sibling .revision only when its size and mtime match the binary; it does not use the running binary's VCS revision.
func BinaryRevisionOf(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	data, err := os.ReadFile(path + ".revision")
	if err != nil {
		return "", false
	}
	return revisionMatch(data, info)
}

func revisionMatch(data []byte, info os.FileInfo) (string, bool) {
	head, rest, ok := strings.Cut(string(data), "\n")
	if !ok || !fullObjectID(head) {
		return "", false
	}
	stamp, _, _ := strings.Cut(rest, "\n")
	if stamp != fmt.Sprintf("%d %d", info.Size(), info.ModTime().UnixNano()) {
		return "", false
	}
	return head, true
}

// Called under mu, before admitting new work, including while auth is paused.
func (e *Engine) checkRebuild(ctx context.Context) error {
	if err := e.collectBuild(ctx); err != nil {
		return err
	}
	if e.switching != nil && e.deps.Clock.Now().Sub(e.switching.since) >= rebuildWaitCap {
		e.deps.Logger.Warn("rebuild wait cap reached; switching", "head", e.switching.head)
		return &ErrRestartInto{Binary: e.switching.binary}
	}
	if !e.retryReady("build") {
		return nil
	}
	if !e.buildChecked {
		if err := e.initRebuild(ctx); err != nil {
			e.retryLater("build")
			return e.buildWarning(ctx, e.state.BinaryRevision, err)
		}
	}
	current, err := e.checkBuildHead(ctx)
	if err != nil {
		return err
	}
	if !current || e.switching == nil || e.building != nil || e.readWorkersActive() {
		return nil
	}
	jobs := make([]*job, 0, len(e.active))
	for _, j := range e.active {
		jobs = append(jobs, j)
	}
	return e.switchAttempts(ctx, jobs)
}

// Hold one snapshot through cancellation so no checked implement can close or open capture while another worker is checked, or before Run.stop.
func (e *Engine) switchAttempts(ctx context.Context, jobs []*job) error {
	e.stageMu.Lock()
	defer e.stageMu.Unlock()
	for _, j := range jobs {
		safe, err := e.canSwitchAttempt(ctx, j)
		if err != nil || !safe {
			return err
		}
	}
	for _, j := range jobs {
		j.mu.Lock()
		j.switching = true
		j.mu.Unlock()
		j.cancel()
	}
	return &ErrRestartInto{Binary: e.switching.binary}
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
		if e.switching == nil {
			e.switching = &buildReady{since: e.deps.Clock.Now()}
			e.wakeInRun(rebuildWaitCap)
			e.deps.Logger.Info("rebuild ready; waiting", "head", j.head, "runs", e.waitingRuns())
		}
		e.switching.binary, e.switching.head = out.binary, j.head
		e.stateRebuild("ready", j.head, nil)
	default:
	}
	return nil
}

func (e *Engine) readWorkersActive() bool {
	return e.maestro != nil || e.approved != nil || e.goalReview != nil || e.brief != nil || len(e.designers) > 0 || e.retro != nil || e.cardSync != nil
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
	workers := []*backgroundJob{e.maestro, e.approved, e.goalReview, e.brief, e.retro}
	for _, worker := range e.designers {
		workers = append(workers, worker)
	}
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

func (e *Engine) canSwitchAttempt(ctx context.Context, j *job) (bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	run := j.last
	if !run.open || run.stage != "implement" {
		return false, nil
	}
	if run.round == 1 && run.continuedFrom == 0 {
		return true, nil
	}
	events, err := e.deps.Store.Events(ctx, run.id)
	if err != nil {
		return false, err
	}
	for _, event := range events {
		if event.Kind == "model_request" {
			return true, nil
		}
	}
	return false, nil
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
	if head == e.buildHead {
		return true, nil
	}
	older, diverged, err := e.rejectOlderHead(ctx, head)
	if err != nil || older {
		return false, err
	}
	return e.startBuild(ctx, head, diverged)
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
	changed, err := e.deps.Git.BuildChanged(ctx, e.buildTried, head)
	if err != nil {
		// Keep operating, but an unknown diff cannot permit a switch.
		e.retryLater("build")
		return false, e.buildWarning(ctx, head, err)
	}
	e.buildHead = head
	if !changed {
		return true, nil
	}
	if diverged {
		e.deps.Logger.Info("rebuild from diverged revision", "head", head, "revision", e.buildTried)
	}
	e.buildTried, e.skippedHead = head, ""
	workCtx, cancel := context.WithCancel(ctx)
	j := &buildJob{head: head, cancel: cancel, done: make(chan buildOutcome, 1)}
	e.building = j
	e.stateRebuild("building", head, nil)
	go func() {
		defer cancel()
		binary, err := e.buildBinary(workCtx, head)
		j.done <- buildOutcome{binary: binary, err: err}
		e.Wake()
	}()
	return false, nil
}

func (e *Engine) initRebuild(ctx context.Context) error {
	revision := os.Getenv("THEORA_REBUILD_SKIP")
	exists := false
	var err error
	if fullObjectID(revision) {
		exists, err = e.deps.Git.CommitExists(ctx, revision)
	}
	if !exists || err != nil {
		e.deps.Logger.Warn("rebuild skip ignored; using binary revision", "revision", revision, "error", err)
		revision = e.state.BinaryRevision
		exists = false
		if revision != "" {
			exists, err = e.deps.Git.CommitExists(ctx, revision)
			if err != nil {
				return err
			}
		}
	}
	e.buildChecked, e.buildOn = true, exists
	e.buildHead, e.buildTried = revision, revision
	e.stateMu.Lock()
	e.writeStateLocked()
	e.stateMu.Unlock()
	if !exists {
		e.deps.Logger.Info("automatic rebuild disabled: binary revision absent from project repository", "binary_revision", revision)
	}
	return nil
}

func (e *Engine) buildWarning(ctx context.Context, head string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	e.deps.Logger.Warn("automatic rebuild failed", "head", head, "error", err)
	return nil
}

func (e *Engine) buildBinary(ctx context.Context, head string) (string, error) {
	path := filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "build")
	if err := e.removeTaskTree(ctx, path, ""); err != nil {
		return "", err
	}
	if err := e.deps.Git.AddWorktree(ctx, path, "", head); err != nil {
		return "", err
	}
	binary, err := e.buildCommands(ctx, path, head)
	cleanup, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return binary, errors.Join(err, e.removeTaskTree(cleanup, path, ""))
}

func (e *Engine) buildCommands(ctx context.Context, path, head string) (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	// Head is a full object id supplied by Git.
	if len(head) < 12 {
		return "", fmt.Errorf("build head is not a full object id")
	}
	dir, err := filepath.Abs(filepath.Join(e.deps.ProjectPath, ".theora", "runtime"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "theora-"+head[:12]+filepath.Ext(executable))
	if err := removeRevisionFile(binary); err != nil {
		return "", err
	}
	buildCtx, cancel := e.deps.Clock.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	opts := gate.Options{Timeout: 10 * time.Minute}
	for _, argv := range [][]string{{"go", "build", "-o", binary, "-buildvcs=false", "./cmd/theora"}, {binary, "version"}} {
		result, err := e.deps.BuildCommand(buildCtx, path, argv, opts)
		if err != nil {
			return "", err
		}
		if result.ExitCode != 0 {
			return "", fmt.Errorf("%s exited %d", argv[0], result.ExitCode)
		}
	}
	resolved, err := gate.BinaryWithin(dir, binary)
	if err != nil {
		return "", err
	}
	if err := writeRevisionFile(resolved, head); err != nil {
		return "", err
	}
	return resolved, nil
}

func removeRevisionFile(binary string) error {
	err := os.Remove(binary + ".revision")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeRevisionFile(binary, head string) error {
	if !fullObjectID(head) {
		return errors.New("build head is not a full commit object id")
	}
	info, err := os.Stat(binary)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("%s\n%d %d\n", head, info.Size(), info.ModTime().UnixNano())
	path := binary + ".revision"
	temp, err := os.CreateTemp(filepath.Dir(path), ".revision-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	_, err = temp.WriteString(body)
	err = errors.Join(err, temp.Close())
	if err != nil {
		return errors.Join(err, os.Remove(name))
	}
	if err := os.Rename(name, path); err != nil {
		return errors.Join(err, os.Remove(name))
	}
	return nil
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
