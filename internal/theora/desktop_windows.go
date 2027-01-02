package theora

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// DesktopSession owns either a local server or an authenticated attachment.
type DesktopSession struct {
	consoleConnection
	ctx       context.Context
	cancel    context.CancelFunc
	stream    io.ReadCloser
	done      <-chan struct{}
	serverErr error
}

func (s *DesktopSession) Closed() bool { return s.ctx.Err() != nil }

func (s *DesktopSession) Origin() string { return s.origin }

func (s *DesktopSession) Login() (string, error) { return s.login(s.ctx) }

// AtWork lists what the end of the console would cut now.
func (s *DesktopSession) AtWork() ([]conversation.Work, error) {
	resp, err := s.request(s.ctx, "GET", "work", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var list []conversation.Work
	return list, json.NewDecoder(resp.Body).Decode(&list)
}

// TellUpdate lets the screens outside the app's window show what the app knows of an update, as JSON.
func (s *DesktopSession) TellUpdate(state []byte) error {
	resp, err := s.request(s.ctx, "POST", "update", bytes.NewReader(state))
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func Connect(ctx context.Context, home, profile string, port ConsolePort) (*DesktopSession, error) {
	if _, err := taskloop.PrepareHome(home); err != nil {
		return nil, err
	}
	ready := make(chan uint16, 1)
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(ctx)
	s := &DesktopSession{ctx: ctx, cancel: cancel}
	go func() {
		s.serverErr = console(ctx, home, profile, port, nil, io.Discard, ready)
		close(done)
	}()
	var actual uint16
	select {
	case actual = <-ready:
		s.done = done
	case <-done:
		err := s.serverErr
		other, ok := errors.AsType[existingServer](err)
		if !ok {
			cancel()
			if err == nil {
				err = lang.Errorf("콘솔이 준비되기 전에 종료되었습니다")
			}
			return nil, err
		}
		actual = other.port
	}
	connection, err := consoleCredentials(home, actual)
	s.consoleConnection = connection
	if err == nil {
		var resp *http.Response
		resp, err = s.request(ctx, "GET", "events", nil)
		if err == nil {
			s.stream = resp.Body
			return s, nil
		}
	}
	cancel()
	if s.done != nil {
		<-s.done
		err = errors.Join(err, s.serverErr)
	}
	return nil, err
}

func (s *DesktopSession) Listen(receive func(DesktopEvent), connection func(error)) error {
	var after uint64
	deliver := func(e DesktopEvent) {
		if e.Sequence != 0 {
			after = e.Sequence
		}
		if e.Language != "" && s.done == nil {
			lang.Set(e.Language)
		}
		receive(e)
	}
	stream := s.stream
	connection(nil)
	for {
		err := readDesktop(stream, deliver)
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		for {
			alive, check := s.alive()
			if check == nil && !alive {
				if s.done != nil {
					<-s.done
					err = errors.Join(err, s.serverErr)
				}
				s.cancel()
				return lang.Errorf("콘솔 서버가 종료되었습니다 · %w", err)
			}
			if check != nil {
				err = check
			}
			connection(err)
			select {
			case <-s.ctx.Done():
				return s.ctx.Err()
			case <-time.After(time.Second):
			}
			resp, retry := s.request(s.ctx, "GET", fmt.Sprintf("events?after=%d", after), nil)
			if retry == nil {
				stream = resp.Body
				connection(nil)
				break
			}
			err = retry
		}
	}
}

func readDesktop(stream io.ReadCloser, receive func(DesktopEvent)) error {
	defer stream.Close()
	dec := json.NewDecoder(stream)
	for {
		var e DesktopEvent
		if err := dec.Decode(&e); err != nil {
			return err
		}
		receive(e)
	}
}

// No window owns the home. A terminal server or standalone tasks may still run.
func StopInstalledHome(home string, progress func(string)) error {
	if err := fileio.EnsurePrivateDirectory(filepath.Join(home, "data")); err != nil {
		return err
	}
	lock := filepath.Join(home, "data", "console.lock")
	release, free, err := fileio.TryLockFile(lock)
	if err != nil {
		return err
	}
	if free {
		return errors.Join(stopOffline(home, progress), release())
	}
	port, err := readPort(lock)
	if err != nil {
		return err
	}
	conn, err := consoleCredentials(home, port)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	return StopHome(home, &DesktopSession{consoleConnection: conn, ctx: ctx, cancel: cancel}, progress)
}

// StopHome waits for the cleanup response and the owning process to release
// the home. Lost streams do not grant permission to abandon a live server.
func StopHome(home string, s *DesktopSession, progress func(string)) (err error) {
	if s == nil {
		return stopOffline(home, progress)
	}
	resp, err := s.request(context.Background(), "POST", "shutdown", nil)
	if err != nil {
		alive, check := s.alive()
		if check != nil || alive {
			return errors.Join(err, check)
		}
		if s.done != nil {
			<-s.done
			err = s.serverErr
		} else {
			err = nil
		}
		return errors.Join(err, stopOffline(home, progress))
	}
	defer resp.Body.Close()
	committed, err := readShutdown(resp.Body, progress)
	if !committed {
		return err
	}
	s.cancel()
	if s.done != nil {
		<-s.done
		if s.serverErr != nil {
			return s.serverErr
		}
		return err
	}
	release, lockErr := fileio.LockFile(context.Background(), s.lock, true)
	if lockErr != nil {
		return errors.Join(err, lockErr)
	}
	return errors.Join(err, release())
}

func stopOffline(home string, progress func(string)) (err error) {
	db, err := store.OpenExisting(home)
	if err != nil || db == nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	release, err := stopRuns(context.Background(), home, db, progress)
	if err != nil {
		return err
	}
	return release()
}

func readShutdown(body io.Reader, progress func(string)) (bool, error) {
	var err error
	dec := json.NewDecoder(body)
	committed := false
	for {
		var update shutdownUpdate
		if err = dec.Decode(&update); err != nil {
			if !committed {
				return false, err
			}
			err = lang.Errorf("콘솔 정리 결과 수신 실패: %w", err)
			break
		}
		if update.Failure != "" {
			err = errors.New(update.Failure)
		}
		if update.Done {
			break
		}
		if err != nil {
			return false, err
		}
		if update.Closing {
			committed = true
		}
		progress(update.Waiting)
	}

	return true, err
}
