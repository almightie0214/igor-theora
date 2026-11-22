package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// A restart tells connected screens before this process stops serving them.
// A test shortens the wait; production keeps one second.
var uiNoticeWait = time.Second

func serveConsole(ctx context.Context, s *store.Store, project, address, wake string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	control := newConsoleControl(ctx, project, wake, newConsoleSignals(ctx))
	return control.serveConsole(ctx, cancel, s, address, wake)
}

func (c *consoleControl) serveConsole(ctx context.Context, cancel context.CancelFunc, s *store.Store, address, wake string) error {
	next, err := serveConsoleControl(ctx, cancel, s, c.home, address, wake, c, uiUpdateAfter)
	if err == nil && next != "" {
		_, wait, startErr := c.start(next, []string{"ui"}, c.home, "ui.log")
		if startErr != nil {
			return startErr
		}
		go func() { _ = wait() }()
	}
	return err
}

type uiUpdateTimer func(time.Duration) (<-chan time.Time, func())

func serveConsoleControl(ctx context.Context, cancel context.CancelFunc, s *store.Store, project, address, wake string, control *consoleControl, after uiUpdateTimer) (next string, err error) {
	defer func() { cancel(); control.joinWork() }()
	if err := console.CheckBuild(consoleFiles); err != nil {
		return "", err
	}
	listener, err := listenConsole(ctx, address)
	if err != nil {
		return "", err
	}
	defer listener.Close()
	closeHub, err := startChangeHub(ctx, project, control.signals)
	if err != nil {
		return "", err
	}
	defer closeHub()
	pidPath := runtimePath(project, "ui.pid")
	if err := writeRuntimeSignal(project, "ui.pid"); err != nil {
		return "", err
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		return "", err
	}
	defer removeUIPID(pidPath, os.Getpid())
	signals := control.signals
	stopWatches, err := signals.watchProjects(ctx, project)
	if err != nil {
		return "", err
	}
	defer stopWatches()
	push, err := control.pushStore()
	if err != nil {
		return "", err
	}
	noticesDone := make(chan error, 1)
	go func() { noticesDone <- control.watchNotices(ctx, push) }()
	defer func() { cancel(); err = errors.Join(err, <-noticesDone) }()
	requests, cancelRequests := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRequests()
	server := &http.Server{Handler: control.handler(uiHandlerControl(s, project, listener.Addr().String(), wake, signals, control)), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return requests }}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	stopTray, trayDone, exitErr := control.tray(control.trayMenu, control.traySelect)
	if exitErr == nil {
		next, exitErr = consoleUIExitWait(ctx, control, done, after, trayDone)
	}
	if next != "" {
		signals.publish(4)
		_ = (clock{}).Wait(ctx, uiNoticeWait)
	}
	// Close admission before Shutdown; Close alone does not wait for handlers.
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), control.shutdownWait)
	defer stop()
	err = exitErr
	if shutdownErr := server.Shutdown(shutdown); shutdownErr != nil {
		err = errors.Join(err, server.Close())
		cancelRequests()
		control.logger.Warn("ui shutdown forced", "error", shutdownErr)
	}
	// The UI context already closed admission; this marker can wait for the lock.
	control.mu.Lock()
	control.closing = true
	control.mu.Unlock()
	if stopTray != nil {
		err = errors.Join(err, stopTray())
	}
	if exitErr == nil {
		if serveErr := <-done; !errors.Is(serveErr, http.ErrServerClosed) {
			err = errors.Join(err, serveErr)
		}
	}
	err = errors.Join(err, control.joinUI(trayDone))
	return next, err
}

func (c *consoleControl) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !c.admitWork() {
			uiRequestError(w, r, lang.Text(lang.Current(), "UI가 종료 중입니다"), http.StatusServiceUnavailable)
			return
		}
		defer c.workWG.Done()
		next.ServeHTTP(w, r)
	})
}

func (c *consoleControl) joinUI(tray <-chan error) error {
	var err error
	if tray != nil {
		for result := range tray {
			err = errors.Join(err, result)
		}
	}
	c.joinWork()
	return err
}

func (c *consoleControl) admitWork() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing || c.ctx.Err() != nil {
		return false
	}
	c.workWG.Add(1)
	return true
}

func (c *consoleControl) joinWork() {
	// Serialize the last admission with Wait, including logins after their HTTP response.
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	c.workWG.Wait()
}

type consoleUIUpdate struct {
	pid   int
	since time.Time
}

func (u *consoleUIUpdate) ready(state consoleRow, now time.Time) bool {
	pid, _ := state["pid"].(int)
	if state["next_ready"] != true {
		*u = consoleUIUpdate{}
		return false
	}
	if u.pid != pid || u.since.IsZero() {
		u.pid, u.since = pid, now
	}
	return now.Sub(u.since) >= 15*time.Second
}

func uiUpdateAfter(delay time.Duration) (<-chan time.Time, func()) {
	timer := time.NewTimer(delay)
	return timer.C, func() { timer.Stop() }
}

func consoleUIExitWait(ctx context.Context, c *consoleControl, done <-chan error, after uiUpdateTimer, tray <-chan error) (string, error) {
	changes, remove, err := c.signals.subscribeChanges(c.home, []string{"run.state"})
	if err != nil {
		return "", err
	}
	defer remove()
	var alarm <-chan time.Time
	stop := func() {}
	defer func() { stop() }()
	type update struct {
		next  string
		ready bool
		delay time.Duration
	}
	results := make(chan update, 1)
	var pending <-chan struct{}
	check := func() {
		alarm, pending = nil, nil // The subscription retains a notice while a check is running.
		if ctx.Err() != nil {
			return
		}
		c.workWG.Go(func() {
			row, _, err := c.lifecycle(ctx, "/ui/update", consoleTarget{Path: c.home})
			if err == nil {
				results <- update{next: row["next"].(string), ready: true}
				return
			}
			c.mu.Lock()
			since := c.uiUpdate.since
			c.mu.Unlock()
			result := update{}
			if !since.IsZero() {
				result.delay = since.Add(15 * time.Second).Sub(c.now())
			}
			results <- result
		})
		stop()
	}
	// Subscribe before the startup read so readiness already present is not lost.
	check()
	for {
		select {
		case err := <-tray:
			return "", errors.Join(errors.New("tray loop exited"), err)
		case err := <-done:
			return "", err
		case <-ctx.Done():
			return "", nil
		case next := <-c.exit:
			return next, nil
		case result := <-results:
			if result.ready {
				select {
				case next := <-c.exit:
					return next, nil
				default:
					return result.next, nil
				}
			}
			pending = changes
			if result.delay > 0 {
				alarm, stop = after(result.delay)
			}
		case <-pending:
			check()
		case <-alarm:
			check()
		}
	}
}

func listenConsole(ctx context.Context, address string) (net.Listener, error) {
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		listener, err := net.Listen("tcp", address)
		if err == nil {
			return listener, nil
		}
		if (clock{}).Wait(deadline, 200*time.Millisecond) != nil {
			_, port, _ := net.SplitHostPort(address)
			return nil, fmt.Errorf(lang.Text(lang.Current(), "%s 포트를 쓰는 프로세스를 종료하라: %w"), port, err)
		}
	}
}

func readUIPID(path string) int {
	data, _ := os.ReadFile(path)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid
}

func removeUIPID(path string, pid int) {
	if readUIPID(path) == pid {
		_ = os.Remove(path)
	}
}
