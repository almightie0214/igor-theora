package theora

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type existingServer struct {
	port uint16
	error
}

func (s existingServer) Unwrap() error { return s.error }

func alreadyRunning(port uint16) error {
	return existingServer{port, lang.Errorf("콘솔이 이미 떠 있음: http://%s", consoleAddress(port))}
}

// Before commit, the HTTP caller owns its wait. After commit, the server
// owns cleanup and all callers may wait for the same result.
type shutdown struct {
	owner               chan struct{}
	committed, finished chan struct{}
	release             func() error
	result              error
}

func newShutdown() shutdown {
	return shutdown{owner: make(chan struct{}, 1), committed: make(chan struct{}), finished: make(chan struct{})}
}

type shutdownUpdate struct {
	Waiting, Failure string
	Closing, Done    bool
}

func (s *shutdown) finish(err error) error {
	s.owner <- struct{}{}
	defer func() { <-s.owner }()
	if s.release != nil {
		err = errors.Join(err, s.release())
	}
	s.result = err
	close(s.finished)
	return err
}

func (a *consoleAPI) shutdownConsole(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	send := func(u shutdownUpdate) bool { return enc.Encode(u) == nil && rc.Flush() == nil }
	last := ""
	progress := func(line string) {
		if last != line {
			last = line
			send(shutdownUpdate{Waiting: line})
		}
	}
	if err := a.commitShutdown(r.Context(), progress); err != nil {
		send(shutdownUpdate{Failure: a.language().Error(err)})
		return
	}
	if !send(shutdownUpdate{Waiting: a.language().Say("콘솔 종료와 샌드박스 정리 중"), Closing: true}) {
		return
	}
	for {
		select {
		case line := <-a.output.progress:
			progress(line)
		case <-a.stop.finished:
		drain:
			for {
				select {
				case line := <-a.output.progress:
					progress(line)
				default:
					break drain
				}
			}
			final := shutdownUpdate{Done: true}
			if a.stop.result != nil {
				final.Failure = a.language().Error(a.stop.result)
			}
			send(final)
			return
		}
	}
}

func (a *consoleAPI) commitShutdown(ctx context.Context, progress func(string)) error {
	s := &a.stop
	select {
	case s.owner <- struct{}{}:
	default:
		progress(a.language().Say("이미 요청한 종료를 기다리는 중"))
		select {
		case <-s.committed:
			return nil
		case <-ctx.Done():
			// Server cancellation after commit applies to ordinary connections,
			// not to the cleanup result awaited by another shutdown caller.
			select {
			case <-s.committed:
				return nil
			default:
				return ctx.Err()
			}
		case s.owner <- struct{}{}:
		}
	}
	defer func() { <-s.owner }()
	if s.release != nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	goOn := a.conversations.Rest()
	release, err := stopRuns(ctx, a.home, a.db, progress)
	if err == nil && ctx.Err() != nil {
		err = errors.Join(ctx.Err(), release())
	}
	if err != nil {
		goOn()
		return err
	}
	s.release = release
	close(s.committed)
	return nil
}

// Admission is closed before the first scan. A launcher holds its shared
// lock even while its child has no stop event. The final exclusive lock
// also waits for the database write after the stop event disappears.
func stopRuns(ctx context.Context, home string, db *store.Store, progress func(string)) (release func() error, err error) {
	unblock, err := db.BlockRuns(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		if release == nil {
			err = errors.Join(err, unblock())
		}
	}()
	sent := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		leave, ok, err := fileio.TryLockFile(filepath.Join(home, "data", "runs.lock"))
		if err != nil {
			return nil, err
		}
		if ok {
			return func() error { return errors.Join(leave(), unblock()) }, nil
		}
		ids, err := db.TaskIDs()
		if err != nil {
			return nil, err
		}
		waiting, err := signalRuns(db, ids, sent)
		if err != nil {
			return nil, err
		}
		if len(waiting) > 0 {
			progress(config.Language(home).Say("Task 멈춤 대기 · %s", strings.Join(waiting, ", ")))
		} else {
			progress(config.Language(home).Say("Task 실행 준비 또는 결과 기록과 정리 대기"))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func signalRuns(db *store.Store, ids []string, sent map[string]bool) ([]string, error) {
	var waiting []string
	for _, id := range ids {
		running, err := db.Running(id)
		if err != nil {
			return nil, err
		}
		if !running {
			continue
		}
		if !sent[id] {
			sent[id], err = db.RequestStop(id)
			if err != nil {
				return nil, err
			}
		}
		waiting = append(waiting, id)
	}
	return waiting, nil
}
