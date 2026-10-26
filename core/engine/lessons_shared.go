package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) sharedLessonTypes(a *attemptState, role string) (string, []lessonType, string) {
	if e.deps.SharedLessonsDir == "" || e.deps.ProjectKey == "" {
		return "", nil, ""
	}
	dir := e.deps.SharedLessonsDir
	if role == "reviewer" {
		dir = filepath.Join(dir, role)
	}
	body, through := e.lessonDigest(a, dir, "shared digest")
	intro, types := splitLessonTypes(body)
	chosen := []lessonType{}
	for _, typ := range types {
		keys, err := digestProjects(typ.text)
		if err != nil {
			e.lessonsWarn(a, "shared digest: "+err.Error())
			return "", nil, ""
		}
		hidden := false
		for _, key := range keys {
			if key == e.deps.ProjectKey {
				hidden = true
			}
		}
		if hidden {
			continue
		}
		lines := []string{}
		for _, line := range strings.Split(typ.text, "\n") {
			if !strings.HasPrefix(line, "- Projects:") {
				lines = append(lines, line)
			}
		}
		typ.id = "shared/" + typ.id
		typ.text = strings.TrimSpace(strings.Join(lines, "\n"))
		chosen = append(chosen, typ)
	}
	return intro, chosen, through
}

// Call under mergeMu, or during reset before the first tick starts writers.
func (e *Engine) shareLessons(ctx context.Context) {
	if e.deps.SharedLessonsDir == "" || e.deps.ProjectKey == "" {
		return
	}
	if err := e.syncSharedLessons(ctx); err != nil {
		e.deps.Logger.Warn("shared lesson sync failed", "reason", err.Error())
	}
}

func (e *Engine) syncSharedLessons(ctx context.Context) (err error) {
	release, err := e.lockLessons(ctx, filepath.Join(e.deps.SharedLessonsDir, "sync.lock"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	for _, material := range []string{"", "reviewer"} {
		if err := e.shareLessonDirectory(ctx, filepath.Join(e.lessonsDir(), material), filepath.Join(e.deps.SharedLessonsDir, material)); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) shareLessonDirectory(ctx context.Context, from, to string) error {
	log, err := os.ReadFile(filepath.Join(from, "log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	texts, err := sharedLessonTexts(from)
	if err != nil {
		return err
	}
	pairs, err := lessonPairs(to)
	if err != nil {
		return err
	}
	for _, id := range strings.Fields(string(log)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := e.deps.ProjectKey + "/" + id
		if pairs[key].order > 0 {
			continue
		}
		text, found := texts[id]
		if !found {
			return fmt.Errorf("logged pair %q is missing", id)
		}
		_, body, _ := strings.Cut(text, "\n")
		if _, found := pairs[key]; !found {
			if err := appendLessonFile(filepath.Join(to, "pairs.md"), "## "+key+"\n"+body); err != nil {
				return err
			}
		}
		if err := appendLessonFile(filepath.Join(to, "log"), key+"\n"); err != nil {
			return err
		}
		pairs[key] = lessonPair{order: 1}
	}
	return nil
}

func (e *Engine) lastSharedPair(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], e.deps.ProjectKey+"/") {
			return lines[i]
		}
	}
	return ""
}

func (e *Engine) lockSharedCurator() (func() error, error) {
	if e.deps.SharedLessonsDir == "" || e.deps.ProjectKey == "" {
		return nil, nil
	}
	for _, material := range []string{"", "reviewer"} {
		data, err := os.ReadFile(filepath.Join(e.deps.SharedLessonsDir, material, "log"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if e.lastSharedPair(strings.Fields(string(data))) != "" {
			release, _, err := codex.TryLockFile(filepath.Join(e.deps.SharedLessonsDir, "curate.lock"))
			return release, err
		}
	}
	return nil, nil
}

// Keep append and the final decision serialized until curate.lock has been released.
func (e *Engine) releaseSharedCurator(ctx context.Context, release func() error) (err error) {
	syncRelease, err := e.lockLessons(ctx, filepath.Join(e.deps.SharedLessonsDir, "sync.lock"))
	if err != nil {
		if ctx.Err() != nil {
			e.lessonsDue()
		}
		return errors.Join(err, release())
	}
	defer func() { err = errors.Join(err, release(), syncRelease()) }()
	batches, _, err := e.curatorCandidates(ctx, true)
	if err != nil {
		return err
	}
	for _, batch := range batches[2:] {
		if len(batch.pairs) >= curatorMinPairs {
			e.lessonsDue()
			return nil
		}
	}
	return nil
}

func (e *Engine) otherSharedCuratorTask(ctx context.Context, material string) (graph.Task, error) {
	dir := e.deps.SharedLessonsDir
	if material == "shared-implementer" {
		dir = filepath.Join(dir, "reviewer")
	}
	data, err := os.ReadFile(filepath.Join(dir, "log"))
	if err != nil {
		return graph.Task{}, err
	}
	pairs, err := lessonPairs(dir)
	if err != nil {
		return graph.Task{}, err
	}
	return e.curatorPairTask(ctx, pairs, e.lastSharedPair(strings.Fields(string(data))))
}

func (batch *curatorBatch) sharedRange(lines []string, start int) (bool, error) {
	batch.through = min(start+160, batch.logEnd)
	batch.projects = make(map[string]bool)
	for _, id := range lines[:batch.through] {
		key, _, _ := strings.Cut(id, "/")
		batch.projects[key] = true
	}
	data, err := os.ReadFile(filepath.Join(batch.dir, "failed"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return false, fmt.Errorf("invalid shared failed batch %q", data)
	}
	through, err := strconv.Atoi(fields[0])
	end, endErr := strconv.Atoi(fields[1])
	return through == batch.through && end == batch.logEnd, errors.Join(err, endErr)
}

func (e *Engine) closeCurator(ctx context.Context, a *attemptState, batch curatorBatch, cause error) error {
	if err := e.closeStage(ctx, a, cause, ""); err != nil {
		return err
	}
	if batch.release == nil {
		return nil
	}
	path := filepath.Join(batch.dir, "failed")
	if failure(cause) == graph.Interrupted {
		return nil
	}
	if cause != nil {
		return os.WriteFile(path, []byte(fmt.Sprintf("%d %d\n", batch.through, batch.logEnd)), 0600)
	}
	if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Keep the stored body bytes, including trailing newlines, rather than the selection loader's normalized text.
func sharedLessonTexts(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	texts := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "pairs.md" && !strings.HasSuffix(entry.Name(), ".pairs.md") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		blocks := strings.Split("\n"+string(data), "\n## ")[1:]
		for i, block := range blocks {
			if i < len(blocks)-1 {
				block += "\n"
			}
			id, _, _ := strings.Cut(block, "\n")
			texts[strings.TrimSuffix(id, "\r")] = "## " + block
		}
	}
	return texts, nil
}
