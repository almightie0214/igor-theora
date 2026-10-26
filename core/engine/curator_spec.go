package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) runCurator(ctx context.Context, a *attemptState, batch curatorBatch, s Settings) (outErr error) {
	if batch.release != nil {
		defer func() { outErr = errors.Join(outErr, batch.release(ctx)) }()
	}
	spec := e.agentSpecWith(ctx, a, "curator", s)
	spec.Packet = fmt.Sprintf("# Task\n\nID: %s\nMaterial: %s\nTarget: %s/%s\n\nNew through: %d (last input log line).\n\n# Current digest\n\n%s\n\n# New pairs (log order)\n\n%s",
		a.task.ID, batch.material, a.task.GoalID, a.task.ID, batch.through, batch.digest, strings.Join(batch.pairs, ""))
	spec.CheckDigest = func(text string) error { return checkDigest(batch, text) }
	result, err := agent.Run(ctx, spec)
	a.usage.Input, a.usage.Output, a.usage.CachedInput = result.Usage.Input, result.Usage.Output, result.Usage.CachedInput
	a.result = result.Digest
	if err == nil && result.Digest == nil {
		err = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if err == nil {
		err = e.writeDigest(ctx, batch, result.Digest.Content)
	}
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: ctx.Err()}
	}
	if err != nil {
		digest := result.Digest
		if digest == nil {
			digest = result.RejectedDigest
		}
		a.result = map[string]any{"digest": digest, "reason": err.Error()}
		e.deps.Logger.Warn("curator failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", "curate", "reason", err.Error())
	}
	if failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(a.task.GoalID+"/"+a.task.ID, a.runID, "curate", err)
		e.providerMu.Unlock()
	}
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if closeErr := e.closeCurator(writeCtx, a, batch, err); closeErr != nil {
		return closeErr
	}
	if err == nil && batch.release == nil {
		e.lessonsDue()
	}
	return nil
}

func checkDigest(batch curatorBatch, text string) error {
	through, err := digestThrough(text)
	if err != nil {
		return err
	}
	if through != batch.through {
		return fmt.Errorf("digest through %d must equal input log line %d", through, batch.through)
	}
	if strings.HasPrefix(batch.material, "shared-") {
		return checkDigestProjects(batch, text)
	}
	return nil
}

func checkDigestProjects(batch curatorBatch, text string) error {
	_, types := splitLessonTypes(text)
	seen := make(map[string]bool)
	for _, section := range types {
		keys, err := digestProjects(section.text)
		if err != nil {
			return fmt.Errorf("type %s: %w", section.id, err)
		}
		for _, key := range keys {
			if !batch.projects[key] {
				return fmt.Errorf("Projects key %q has no pair through %d", key, batch.through)
			}
			seen[key] = true
		}
	}
	for _, pair := range batch.pairs {
		id, _, _ := strings.Cut(strings.TrimPrefix(pair, "## "), "\n")
		key, _, _ := strings.Cut(id, "/")
		if !seen[key] {
			return fmt.Errorf("batch project %q is missing from Projects", key)
		}
	}
	return nil
}

func digestProjects(text string) ([]string, error) {
	var keys []string
	lines := 0
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "- Projects:") {
			continue
		}
		lines++
		for _, key := range strings.Split(strings.TrimPrefix(line, "- Projects:"), ",") {
			key = strings.TrimSpace(key)
			if key == "" {
				return nil, errors.New("Projects must contain at least one nonempty key")
			}
			keys = append(keys, key)
		}
	}
	if lines != 1 {
		return nil, errors.New("each type must have exactly one Projects line")
	}
	return keys, nil
}

func (e *Engine) writeDigest(ctx context.Context, batch curatorBatch, text string) error {
	if err := checkDigest(batch, text); err != nil {
		return err
	}
	e.mergeMu.Lock()
	defer e.unlockMerge()
	if err := ctx.Err(); err != nil {
		return err
	}
	return replaceDigest(batch.dir, batch.digest, text)
}

// Replace the current edition in one rename so a stopped process leaves either edition, never a missing digest.
func replaceDigest(dir, before, text string) (err error) {
	file, err := os.CreateTemp(dir, "digest-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.Remove(file.Name()); !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, writeErr := file.WriteString(text)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	current := filepath.Join(dir, "digest.md")
	if err := archiveDigest(dir, before); err != nil {
		return err
	}
	return os.Rename(file.Name(), current)
}

// A hard link publishes the old edition atomically and keeps it readable as digest.md; a retry may find that archive.
func archiveDigest(dir, before string) error {
	if before == "" {
		return nil
	}
	through, err := digestThrough(before)
	if err != nil {
		return err
	}
	archive := filepath.Join(dir, fmt.Sprintf("digest-%d.md", through))
	if err := os.Link(filepath.Join(dir, "digest.md"), archive); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		data, err := os.ReadFile(archive)
		if err != nil {
			return err
		}
		if string(data) != before {
			return fmt.Errorf("digest archive %d differs from current edition", through)
		}
	}
	return nil
}

func cutRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
