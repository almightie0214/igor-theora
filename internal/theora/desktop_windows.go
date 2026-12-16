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

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// DesktopSession owns either a local server or an authenticated attachment.
type DesktopSession struct {
	origin, token string
	done          <-chan error
	cancel        context.CancelFunc
	stream        io.ReadCloser
}

func (s *DesktopSession) Login() string { return s.origin + "/login?token=" + s.token }

func (s *DesktopSession) request(ctx context.Context, method, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.origin+"/api/desktop/"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Origin", s.origin)
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.AddCookie(&http.Cookie{Name: "theora_console", Value: s.token})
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
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(ctx)
	go func() { done <- console(ctx, home, profile, []string{"--addr", addr}, nil, io.Discard, ready) }()
	s := &DesktopSession{}
	var actual string
	select {
	case actual = <-ready:
		s.done = done
	case err := <-done:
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
		err = errors.Join(err, <-s.done)
	}
	return nil, err
}

func (s *DesktopSession) Listen(receive func(DesktopEvent)) error {
	defer s.cancel()
	defer s.stream.Close()
	dec := json.NewDecoder(s.stream)
	for {
		var e DesktopEvent
		if err := dec.Decode(&e); err != nil {
			return err
		}
		receive(e)
	}
}

// StopHome follows the same shutdown protocol for both kinds of server.
// A disconnected app can still stop runs launched from a terminal.
func StopHome(home string, s *DesktopSession, progress func(string)) (err error) {
	if s == nil {
		db, err := store.OpenExisting(home)
		if err != nil || db == nil {
			return err
		}
		defer func() { err = errors.Join(err, db.Close()) }()
		release, err := stopRuns(home, db, progress)
		if err != nil {
			return err
		}
		return release()
	}
	resp, err := s.request(context.Background(), "POST", "shutdown")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(resp.Body)
	for {
		var update shutdownUpdate
		if err := dec.Decode(&update); err != nil {
			return err
		}
		if update.Failure != "" {
			return errors.New(update.Failure)
		}
		progress(update.Waiting)
		if update.Closing {
			break
		}
	}
	s.cancel()
	if s.done != nil {
		return <-s.done
	}
	release, err := fileio.LockFile(context.Background(), filepath.Join(home, "data", "console.lock"), true)
	if err != nil {
		return err
	}
	return release()
}
