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

	"github.com/almightie0214/igor-theora/core/fileio"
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
	logEnd        int
	pairs         []string
	projects      map[string]bool
	task          graph.Task
	release       func(context.Context) error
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
	batch, err := e.curatorSelection(ctx)
	if err != nil {
		e.deps.Logger.Warn("curator input unavailable", "stage", "curate", "reason", err.Error())
		return nil
	}
	if len(batch.pairs) < curatorMinPairs {
		return nil
	}
	return e.startCurator(ctx, batch, s)
}

// The caller holds mergeMu; only a selected shared worker takes ownership of the file lock.
func (e *Engine) curatorSelection(ctx context.Context) (curatorBatch, error) {
	release, err := e.lockSharedCurator()
	var batch curatorBatch
	if err == nil {
		batch, err = e.curatorInput(ctx, release != nil)
	}
	e.unlockMerge()
	if release != nil {
		if err == nil && strings.HasPrefix(batch.material, "shared-") {
			batch.release = func(ctx context.Context) error { return e.releaseSharedCurator(ctx, release) }
		} else {
			err = errors.Join(err, e.releaseSharedCurator(ctx, release))
		}
	}
	return batch, err
}

func (e *Engine) startCurator(ctx context.Context, batch curatorBatch, s Settings) (err error) {
	defer func() {
		if err != nil && batch.release != nil {
			err = errors.Join(err, batch.release(ctx))
		}
	}()
	a := &attemptState{task: batch.task, stage: "curate", worktree: e.deps.ProjectPath}
	a.runID, err = e.deps.Store.StartRun(ctx, store.Run{GoalID: a.task.GoalID, TaskID: a.task.ID,
		Stage: "curate", StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"material": batch.material, "through": batch.through}); err != nil {
		return errors.Join(err, e.closeCurator(ctx, a, batch, err))
	}
	e.startBackground(ctx, &e.curator, &backgroundJob{runID: a.runID}, func(workCtx context.Context) error {
		return e.runCurator(workCtx, a, batch, s)
	})
	return nil
}

func (e *Engine) curatorInput(ctx context.Context, shared bool) (curatorBatch, error) {
	batches, lastIndex, err := e.curatorCandidates(ctx, shared)
	if err != nil {
		return curatorBatch{}, err
	}
	for step := 1; step <= len(batches); step++ {
		batch := batches[(lastIndex+step)%len(batches)]
		if len(batch.pairs) >= curatorMinPairs {
			return batch, nil
		}
	}
	return curatorBatch{}, nil
}

func (e *Engine) curatorCandidates(ctx context.Context, shared bool) ([]curatorBatch, int, error) {
	last, recent, err := e.curatorHistory(ctx)
	if err != nil {
		return nil, 0, err
	}
	materials := []string{"implementer", "reviewer", "shared-implementer", "shared-reviewer"}
	dirs := []string{e.lessonsDir(), filepath.Join(e.lessonsDir(), "reviewer"), e.deps.SharedLessonsDir, filepath.Join(e.deps.SharedLessonsDir, "reviewer")}
	batches := make([]curatorBatch, len(materials))
	lastIndex := -1
	for i, material := range materials {
		if material == last {
			lastIndex = i
		}
		if i >= 2 && !shared {
			continue
		}
		batch, err := e.curatorDirectory(ctx, dirs[i], material)
		if err != nil {
			return nil, 0, err
		}
		prior := recent[material]
		if i >= 2 || !(prior.failed && prior.Through == batch.through) {
			batches[i] = batch
		}
	}
	return batches, lastIndex, nil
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
		if _, found := recent[note.Material]; !found && (note.Material == "implementer" || note.Material == "reviewer") {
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
	shared := strings.HasPrefix(material, "shared-")
	lastID := lines[len(lines)-1]
	if shared {
		lastID = e.lastSharedPair(lines)
	}
	digest, start, err := readCuratorDigest(dir, len(lines))
	if err != nil {
		return batch, err
	}
	batch.digest = digest
	if len(lines)-start < curatorMinPairs {
		return batch, nil
	}
	batch.logEnd = len(lines)
	batch.through = len(lines)
	if shared {
		blocked, err := batch.sharedRange(lines, start)
		if err != nil || blocked {
			return batch, err
		}
	}
	pairs, err := lessonPairs(dir)
	if err != nil {
		return batch, err
	}
	for _, id := range lines[start:batch.through] {
		pair, ok := pairs[strings.TrimSuffix(id, "\r")]
		if !ok {
			return batch, fmt.Errorf("logged pair %q is missing", id)
		}
		batch.pairs = append(batch.pairs, pair.text)
	}
	if shared && lastID == "" {
		batch.task, err = e.otherSharedCuratorTask(ctx, material)
	} else {
		batch.task, err = e.curatorPairTask(ctx, pairs, lastID)
	}
	return batch, err
}

func readCuratorDigest(dir string, logEnd int) (string, int, error) {
	digest, err := fileio.ReadFile(filepath.Join(dir, "digest.md"))
	if errors.Is(err, os.ErrNotExist) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	start, err := digestThrough(string(digest))
	if err != nil {
		return "", 0, err
	}
	if start > logEnd {
		return "", 0, fmt.Errorf("digest through %d exceeds log length %d", start, logEnd)
	}
	return string(digest), start, nil
}

func (e *Engine) curatorPairTask(ctx context.Context, pairs map[string]lessonPair, id string) (graph.Task, error) {
	pair, found := pairs[strings.TrimSuffix(id, "\r")]
	if !found {
		return graph.Task{}, fmt.Errorf("target pair %q is missing", id)
	}
	_, taskLine, _ := strings.Cut(pair.text, "\n- task: ")
	taskLine, _, _ = strings.Cut(taskLine, "\n")
	name, _, _ := strings.Cut(taskLine, " attempt ")
	goal, task, ok := strings.Cut(name, "/")
	if !ok {
		return graph.Task{}, fmt.Errorf("last pair has invalid task %q", name)
	}
	return e.deps.Store.Task(ctx, graph.TaskRef{GoalID: goal, ID: task})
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
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, e.deps.Clock.Now()); err != nil {
				return err
			}
		}
	}
	e.shareLessons(ctx)
	e.lessonsDue()
	return nil
}
