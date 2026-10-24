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

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func serveConsole(ctx context.Context, s *store.Store, project, address, wake string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	return serveConsoleControl(ctx, cancel, s, project, address, wake, newConsoleControl(ctx, project, wake, newConsoleSignals()))
}

func serveConsoleControl(ctx context.Context, cancel context.CancelFunc, s *store.Store, project, address, wake string, control *consoleControl) error {
	defer func() { cancel(); control.joinPortalLogins() }()
	listener, err := listenConsole(ctx, address)
	if err != nil {
		return err
	}
	defer listener.Close()
	closeHub, err := startChangeHub(ctx, project, control.signals)
	if err != nil {
		return err
	}
	defer closeHub()
	pidPath := runtimePath(project, "ui.pid")
	if err := writeRuntimeSignal(project, "ui.pid"); err != nil {
		return err
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		return err
	}
	defer removeUIPID(pidPath, os.Getpid())
	signals := control.signals
	stopWatches, err := signals.watchProjects(ctx, project)
	if err != nil {
		return err
	}
	defer stopWatches()
	telegramDone := make(chan struct{})
	go func() { defer close(telegramDone); control.telegram.poll(ctx, s, (clock{}).Wait) }()
	noticesDone := make(chan struct{})
	go func() { defer close(noticesDone); control.telegram.watch(ctx, s) }()
	defer func() { cancel(); <-telegramDone; <-noticesDone }()
	server := &http.Server{Handler: uiHandlerControl(s, project, listener.Addr().String(), wake, signals, control), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	next, serveErr := consoleUIExit(ctx, control, done)
	if serveErr != nil {
		return serveErr
	}
	if next != "" {
		signals.publish(4)
		_ = (clock{}).Wait(ctx, time.Second)
	}
	// Cancel SSE, login, and watch before Shutdown waits for active handlers.
	cancel()
	control.joinPortalLogins()
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	err = server.Shutdown(shutdown)
	if err != nil {
		err = errors.Join(err, server.Close())
	}
	if serveErr := <-done; !errors.Is(serveErr, http.ErrServerClosed) {
		err = errors.Join(err, serveErr)
	}
	<-telegramDone
	<-noticesDone
	removeUIPID(pidPath, os.Getpid())
	if err == nil && next != "" {
		_, wait, startErr := control.start(next, []string{"ui"}, project, "ui.log")
		if startErr != nil {
			return startErr
		}
		go func() { _ = wait() }()
	}
	return err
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

func consoleUIExit(ctx context.Context, c *consoleControl, done <-chan error) (string, error) {
	return consoleUIExitWait(ctx, c, done, func(delay time.Duration) (<-chan time.Time, func()) {
		timer := time.NewTimer(delay)
		return timer.C, func() { timer.Stop() }
	})
}

func consoleUIExitWait(ctx context.Context, c *consoleControl, done <-chan error, after func(time.Duration) (<-chan time.Time, func())) (string, error) {
	changes, remove, err := c.signals.subscribeChanges(c.home, []string{"run.state"})
	if err != nil {
		return "", err
	}
	defer remove()
	var alarm <-chan time.Time
	stop := func() {}
	defer func() { stop() }()
	check := func() {
		stop()
		alarm = nil
		row, _, err := c.lifecycle(ctx, "/ui/update", consoleTarget{Path: c.home, Wake: ""})
		if err == nil {
			select {
			case c.exit <- row["next"].(string):
			default:
			}
			return
		}
		c.mu.Lock()
		since := c.uiUpdate.since
		c.mu.Unlock()
		if delay := since.Add(15 * time.Second).Sub(c.now()); !since.IsZero() && delay > 0 {
			alarm, stop = after(delay)
		}
	}
	// Subscribe before the startup read so readiness already present is not lost.
	check()
	for {
		select {
		case err := <-done:
			return "", err
		case <-ctx.Done():
			return "", nil
		case next := <-c.exit:
			return next, nil
		case <-changes:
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
