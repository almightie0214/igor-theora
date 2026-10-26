package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
	// Keep the signal across rebuilds and a merged-tree gate's potentially long-held mutex.
	if e.building != nil || e.switching != nil || (e.deps.Switch != nil && e.deps.Switch.Pending()) || !e.mergeMu.TryLock() {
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
	return e.startCurator(ctx, batch, s)
}

func (e *Engine) startCurator(ctx context.Context, batch curatorBatch, s Settings) error {
	a := &attemptState{task: batch.task, stage: "curate", worktree: e.deps.ProjectPath}
	var err error
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID,
		Stage: "curate", StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"material": batch.material, "through": batch.through}); err != nil {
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
	last, recent, err := e.curatorHistory(ctx)
	if err != nil {
		return curatorBatch{}, err
	}
	var eligible []curatorBatch
	for _, batch := range []curatorBatch{implementer, reviewer} {
		prior := recent[batch.material]
		if len(batch.pairs) >= curatorMinPairs && !(prior.failed && prior.Through == batch.through) {
			eligible = append(eligible, batch)
		}
	}
	if len(eligible) == 0 {
		return curatorBatch{}, nil
	}
	if len(eligible) == 2 && last == "implementer" {
		return eligible[1], nil
	}
	return eligible[0], nil
}

type curatorRecord struct {
	Material string `json:"material"`
	Through  int    `json:"through"`
	failed   bool
}

func (e *Engine) curatorHistory(ctx context.Context) (string, map[string]curatorRecord, error) {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return "", nil, err
	}
	var runs []store.Run
	for _, task := range tasks {
		rows, err := e.deps.Store.Runs(ctx, ref(task), nil)
		if err != nil {
			return "", nil, err
		}
		for _, run := range rows {
			if run.Stage == "curate" {
				runs = append(runs, run)
			}
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].ID > runs[j].ID })
	last := ""
	recent := map[string]curatorRecord{}
	for _, run := range runs {
		note, err := e.curatorRunNote(ctx, run.ID)
		if err != nil {
			return "", nil, err
		}
		if last == "" {
			last = note.Material
		}
		if _, found := recent[note.Material]; !found {
			note.failed = run.Status == "failed"
			recent[note.Material] = note
		}
		if len(recent) == 2 {
			break
		}
	}
	return last, recent, nil
}

func (e *Engine) curatorRunNote(ctx context.Context, runID int64) (curatorRecord, error) {
	events, err := e.deps.Store.Events(ctx, runID)
	if err != nil {
		return curatorRecord{}, err
	}
	for _, event := range events {
		var note curatorRecord
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && (note.Material != "" || note.Through != 0) {
			if note.Material == "" {
				note.Material = "implementer"
			}
			return note, nil
		}
	}
	return curatorRecord{Material: "implementer"}, nil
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
	e.shareLessons(ctx)
	e.lessonsDue()
	return nil
}
