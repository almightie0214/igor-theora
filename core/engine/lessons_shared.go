package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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
