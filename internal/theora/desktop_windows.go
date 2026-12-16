package theora

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// DesktopSession owns either a local server or an authenticated attachment.
type DesktopSession struct {
	origin, token, lock string
	ctx                 context.Context
	cancel              context.CancelFunc
	stream              io.ReadCloser
	done                <-chan struct{}
	serverErr           error
}

func (s *DesktopSession) Closed() bool { return s.ctx.Err() != nil }

func (s *DesktopSession) Origin() string { return s.origin }

func (s *DesktopSession) Login() (string, error) {
	resp, err := s.request(s.ctx, "POST", "login")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var path string
	if err = json.NewDecoder(resp.Body).Decode(&path); err != nil {
		return "", err
	}
	if !strings.HasPrefix(path, "/login?code=") {
		return "", errors.New("로그인 주소를 받지 못했습니다")
	}
	return s.origin + path, nil
}

// The event stream can disappear while the server is still running.
// Never send a secret to a stale address on reconnect.
func (s *DesktopSession) alive() (bool, error) {
	release, free, err := fileio.TryLockFile(s.lock)
	if err != nil {
		return false, err
	}
	if free {
		return false, release()
	}
	addrErr := existingConsole(s.lock)
	other, ok := errors.AsType[existingServer](addrErr)
	if !ok {
		return false, fmt.Errorf("%s 주소를 읽지 못했습니다: %w", s.lock, addrErr)
	}
	return "http://"+string(other) == s.origin, nil
}

func (s *DesktopSession) request(ctx context.Context, method, path string) (*http.Response, error) {
	alive, err := s.alive()
	if err != nil {
		return nil, err
	}
	if !alive {
		return nil, errors.New("콘솔 서버가 종료되었습니다")
	}
	req, err := http.NewRequestWithContext(ctx, method, s.origin+"/api/desktop/"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Origin", s.origin)
	req.Header.Set("Authorization", "Bearer "+s.token)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err == nil && resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, fmt.Errorf("콘솔 %s: %s", path, resp.Status)
	}
	return resp, err
}

func Connect(ctx context.Context, home, profile, addr string) (*DesktopSession, error) {
	if _, err := taskloop.PrepareHome(home); err != nil {
		return nil, err
	}
	ready := make(chan string, 1)
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(ctx)
	s := &DesktopSession{ctx: ctx, cancel: cancel, lock: filepath.Join(home, "data", "console.lock")}
	go func() {
		s.serverErr = console(ctx, home, profile, []string{"--addr", addr}, nil, io.Discard, ready)
		close(done)
	}()
	var actual string
	select {
	case actual = <-ready:
		s.done = done
	case <-done:
		err := s.serverErr
		other, ok := errors.AsType[existingServer](err)
		if !ok {
			cancel()
			if err == nil {
				err = errors.New("콘솔이 준비되기 전에 종료되었습니다")
			}
			return nil, err
		}
		actual = string(other)
	}
	endpoint, err := netip.ParseAddrPort(actual)
	if err != nil || !endpoint.Addr().IsLoopback() {
		cancel()
		return nil, errors.New("홈에 기록된 콘솔 주소가 올바르지 않습니다")
	}
	s.origin = "http://" + actual
	data, err := fileio.ReadFile(filepath.Join(home, "config", "console-token"))
	if err == nil {
		s.token, err = validateToken(data)
	}
	if err == nil {
		var resp *http.Response
		resp, err = s.request(ctx, "GET", "events")
		if err == nil {
			s.stream = resp.Body
			s.cancel = cancel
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

func (s *DesktopSession) Listen(receive func(DesktopEvent)) error {
	stream := s.stream
	for {
		err := readDesktop(stream, receive)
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
				return fmt.Errorf("콘솔 서버가 종료되었습니다 · %w", err)
			}
			if check != nil {
				err = check
			}
			receive(DesktopEvent{Line: &DesktopLine{"error", "콘솔 사건을 다시 연결하는 중 · " + err.Error()}})
			select {
			case <-s.ctx.Done():
				return s.ctx.Err()
			case <-time.After(time.Second):
			}
			resp, retry := s.request(s.ctx, "GET", "events")
			if retry == nil {
				stream = resp.Body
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

// StopHome waits for the cleanup response and the owning process to release
// the home. Lost streams do not grant permission to abandon a live server.
func StopHome(home string, s *DesktopSession, progress func(string)) (err error) {
	if s == nil {
		return stopOffline(home, progress)
	}
	resp, err := s.request(context.Background(), "POST", "shutdown")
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
			err = fmt.Errorf("콘솔 정리 결과 수신 실패: %w", err)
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
