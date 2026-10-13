package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const curatorMinPairs = 20

// Tasks no longer select the curator role; it runs only in a curate row.
func curatorTask(string) bool     { return false }
func implementRole(string) string { return "implementer" }

type curatorBatch struct {
	digest  string
	through int
	pairs   []string
	task    graph.Task
}

// Snapshot under the same mutex as pair recording. The worker never rereads
// the log: pairs appended while the model runs belong to the next digest.
func (e *Engine) checkCurator(ctx context.Context) error {
	select {
	case <-e.curateDue:
	default:
		return nil
	}
	if !e.ctl.ancillary() {
		return nil
	}
	s := e.settings()
	if (s.Roles.Curator.Provider == "" && len(s.Roles.Curator.Fallback) == 0) || e.curator != nil || !e.canStart() {
		return nil
	}
	// A merged-tree gate may hold this mutex for minutes. Do not hold up
	// completion collection or admission while waiting for a lessons snapshot.
	if !e.mergeMu.TryLock() {
		select {
		case e.curateDue <- struct{}{}:
		default:
		}
		return nil
	}
	batch, err := e.curatorInput(ctx)
	e.mergeMu.Unlock()
	if err != nil {
		e.deps.Logger.Warn("curator input unavailable", "stage", "curate", "reason", err.Error())
		return nil
	}
	if len(batch.pairs) < curatorMinPairs {
		return nil
	}
	a := &attemptState{task: batch.task, stage: "curate", worktree: e.deps.ProjectPath}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID,
		Stage: "curate", StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	workCtx, cancel := context.WithCancel(ctx)
	j := &maestroJob{cancel: cancel, done: make(chan error, 1), runID: a.runID}
	e.curator = j
	go func() {
		defer cancel()
		j.done <- e.runCurator(workCtx, a, batch, s)
		e.Wake()
	}()
	return nil
}

func (e *Engine) curatorInput(ctx context.Context) (curatorBatch, error) {
	var batch curatorBatch
	data, err := os.ReadFile(filepath.Join(e.lessonsDir(), "log"))
	if errors.Is(err, os.ErrNotExist) {
		return batch, nil
	}
	if err != nil {
		return batch, err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(data) == 0 {
		return batch, nil
	}
	digest, err := os.ReadFile(filepath.Join(e.lessonsDir(), "digest.md"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return batch, err
	}
	start := 0
	if err == nil {
		start, err = digestThrough(string(digest))
		if err != nil {
			return batch, err
		}
		batch.digest = string(digest)
	}
	if start > len(lines) {
		return batch, fmt.Errorf("digest through %d exceeds log length %d", start, len(lines))
	}
	if len(lines)-start < curatorMinPairs {
		return batch, nil
	}
	pairs, err := e.lessonPairs()
	if err != nil {
		return batch, err
	}
	for _, id := range lines[start:] {
		pair, ok := pairs[strings.TrimSuffix(id, "\r")]
		if !ok {
			return batch, fmt.Errorf("logged pair %q is missing", id)
		}
		batch.pairs = append(batch.pairs, pair.text)
	}
	batch.through = len(lines)
	last := batch.pairs[len(batch.pairs)-1]
	_, taskLine, _ := strings.Cut(last, "\n- task: ")
	name, _, _ := strings.Cut(taskLine, " attempt ")
	goal, task, ok := strings.Cut(name, "/")
	if !ok {
		return batch, fmt.Errorf("last pair has invalid task %q", name)
	}
	batch.task, err = e.deps.Store.Task(ctx, graph.TaskRef{GoalID: goal, ID: task})
	return batch, err
}

func digestThrough(text string) (int, error) {
	if _, reason := parseDigest(text); reason != "" {
		return 0, fmt.Errorf("invalid digest: %s", reason)
	}
	first, _, _ := strings.Cut(text, "\n")
	value := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(first, "\r"), "<!-- theora-lessons through="), " -->")
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("invalid digest through: %w", err)
	}
	return n, nil
}

// A curate row belongs to a Task but not to its attempt lifecycle. Close
// rows left by a stopped process even when their Task is already done.
func (e *Engine) resetCurator(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		runs, err := e.deps.Store.OpenRuns(ctx, ref(task))
		if err != nil {
			return err
		}
		for _, run := range runs {
			if run.Stage != "curate" {
				continue
			}
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now()); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) collectCurator() error {
	if e.curator == nil {
		return nil
	}
	select {
	case err := <-e.curator.done:
		e.curator = nil
		return err
	default:
		return nil
	}
}
