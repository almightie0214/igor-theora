package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func eventsCompact(ctx context.Context, project string, out, stderr io.Writer) (code int, err error) {
	root, err := engineRoot()
	if err != nil {
		return 1, err
	}
	release, acquired, err := codex.TryLockFile(filepath.Join(root, ".theora", "data", "engine.lock"))
	if err != nil {
		return 1, err
	}
	if !acquired {
		return 1, errors.New(lang.Text(lang.Current(), "theora run이 실행 중이다"))
	}
	defer func() {
		err = errors.Join(err, release())
		if err != nil {
			code = 1
		}
	}()
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	if _, err := os.Stat(path); err != nil {
		return 1, fmt.Errorf("find events database: %w", err)
	}
	s, err := store.Open(path)
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil {
			code = 1
		}
	}()
	var reportErr error
	stats, err := s.CompactEvents(ctx, engine.CompactRequests, func(id int64, failure error) {
		_, writeErr := fmt.Fprintf(stderr, "run %d: %s\n", id, failure)
		reportErr = errors.Join(reportErr, writeErr)
	})
	if err != nil {
		return 1, errors.Join(err, reportErr)
	}
	_, err = fmt.Fprintf(out, "changed runs: %d, skipped runs: %d, failed runs: %d, file bytes: %d -> %d\n", stats.Changed, stats.Skipped, stats.Failed, stats.BeforeBytes, stats.AfterBytes)
	err = errors.Join(err, reportErr)
	if stats.Failed > 0 || err != nil {
		return 1, err
	}
	return 0, nil
}
