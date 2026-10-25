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

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const curatorMinPairs = 20

func curatorTask(string) bool     { return false }
func implementRole(string) string { return "implementer" }

type curatorBatch struct {
	dir, material string
	digest        string
	through       int
	pairs         []string
	task          graph.Task
}

// Snapshot under the same mutex as pair recording; the worker never rereads the log, so pairs appended during the run belong to the next digest.
func (e *Engine) checkCurator(ctx context.Context) error {
	// A successful worker signals before its completion is collected; keep that signal until the slot is free.
	if e.curator != nil {
		return nil
	}
	select {
	case <-e.curateDue:
	default:
		return nil
	}
	if !e.ctl.ancillary() {
		return nil
	}
	s := e.settings()
	if (s.Roles.Curator.Provider == "" && len(s.Roles.Curator.Fallback) == 0) || !e.canStart() {
		return nil
	}
	// A merged-tree gate may hold this mutex for minutes; do not block completion or admission on the lessons snapshot.
	if !e.mergeMu.TryLock() {
		select {
		case e.curateDue <- struct{}{}:
		default:
		}
		return nil
	}
	batch, err := e.curatorInput(ctx)
	e.unlockMerge()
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
	if err := e.writeNote(ctx, a.runID, map[string]string{"material": batch.material}); err != nil {
		return errors.Join(err, e.closeStage(ctx, a, err, ""))
	}
	e.startBackground(ctx, &e.curator, &backgroundJob{runID: a.runID}, func(workCtx context.Context) error {
		return e.runCurator(workCtx, a, batch, s)
	})
	return nil
}

func (e *Engine) curatorInput(ctx context.Context) (curatorBatch, error) {
	implementer, err := e.curatorDirectory(ctx, e.lessonsDir(), "implementer")
	if err != nil {
		return curatorBatch{}, err
	}
	reviewer, err := e.curatorDirectory(ctx, filepath.Join(e.lessonsDir(), "reviewer"), "reviewer")
	if err != nil {
		return curatorBatch{}, err
	}
	if len(implementer.pairs) < curatorMinPairs {
		return reviewer, nil
	}
	if len(reviewer.pairs) < curatorMinPairs {
		return implementer, nil
	}
	last, err := e.lastCuratorMaterial(ctx)
	if err != nil {
		return curatorBatch{}, err
	}
	if last == "implementer" {
		return reviewer, nil
	}
	return implementer, nil
}

func (e *Engine) lastCuratorMaterial(ctx context.Context) (string, error) {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return "", err
	}
	var last store.Run
	for _, task := range tasks {
		run, err := e.deps.Store.LastRun(ctx, ref(task), "curate")
		if errors.Is(err, store.ErrRunNotFound) {
			continue
		}
		if err != nil {
			return "", err
		}
		if run.ID > last.ID {
			last = run
		}
	}
	if last.ID == 0 {
		return "", nil
	}
	events, err := e.deps.Store.Events(ctx, last.ID)
	if err != nil {
		return "", err
	}
	for _, event := range events {
		var note struct {
			Material string `json:"material"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Material != "" {
			return note.Material, nil
		}
	}
	return "implementer", nil
}

func (e *Engine) curatorDirectory(ctx context.Context, dir, material string) (curatorBatch, error) {
	batch := curatorBatch{dir: dir, material: material}
	data, err := os.ReadFile(filepath.Join(dir, "log"))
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
	digest, err := os.ReadFile(filepath.Join(dir, "digest.md"))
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
	pairs, err := lessonPairs(dir)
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
	taskLine, _, _ = strings.Cut(taskLine, "\n")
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

// A curate row is outside the Task attempt lifecycle, so close a stopped process's rows even when the Task is already done.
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
