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

	"github.com/almightie0214/igor-theora/core/store"
)

func serveConsole(ctx context.Context, s *store.Store, project, address, wake string) error {
	listener, err := listenConsole(ctx, address)
	if err != nil {
		return err
	}
	defer listener.Close()
	pidPath := runtimePath(project, "ui.pid")
	if err := writeRuntimeSignal(project, "ui.pid"); err != nil {
		return err
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		return err
	}
	defer removeUIPID(pidPath, os.Getpid())
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	signals := newConsoleSignals()
	control := newConsoleControl(ctx, project, wake, signals)
	go signals.watch(ctx, wake)
	telegramDone := make(chan struct{})
	go func() { defer close(telegramDone); control.telegram.poll(ctx, s, (clock{}).Wait) }()
	noticesDone := make(chan struct{})
	go func() { defer close(noticesDone); control.telegram.watch(ctx, s) }()
	defer func() { cancel(); <-telegramDone; <-noticesDone }()
	server := &http.Server{Handler: uiHandlerControl(s, project, listener.Addr().String(), wake, signals, control), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	next := ""
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	case next = <-control.exit:
	}
	// Cancel SSE/login/watch contexts before Shutdown waits for active handlers.
	cancel()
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
			return nil, fmt.Errorf("%s 포트를 쓰는 프로세스를 종료하라: %w", port, err)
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
