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
	next, err := serveConsoleControl(ctx, cancel, s, c.home, address, wake, c)
	if err == nil && next != "" {
		_, wait, startErr := c.start(next, []string{"ui"}, c.home, "ui.log")
		if startErr != nil {
			return startErr
		}
		go func() { _ = wait() }()
	}
	return err
}

func serveConsoleControl(ctx context.Context, cancel context.CancelFunc, s *store.Store, project, address, wake string, control *consoleControl) (next string, err error) {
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
	requests, cancelRequests := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRequests()
	server := &http.Server{Handler: control.handler(uiHandlerControl(s, project, listener.Addr().String(), wake, signals, control)), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return requests }}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	next, exitErr := consoleUIExitWait(ctx, control, done)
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
	if exitErr == nil {
		if serveErr := <-done; !errors.Is(serveErr, http.ErrServerClosed) {
			err = errors.Join(err, serveErr)
		}
	}
	control.joinWork()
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

func consoleUIExitWait(ctx context.Context, c *consoleControl, done <-chan error) (string, error) {
	select {
	case err := <-done:
		return "", err
	case <-ctx.Done():
		return "", nil
	case next := <-c.exit:
		return next, nil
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
