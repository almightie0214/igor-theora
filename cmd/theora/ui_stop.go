package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"os"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

type uiStopOptions struct {
	address, path string
	timeout       time.Duration
	alive         func(int) bool
	kill          func(int) error
	wait          func(context.Context, int) bool
}

func stopUI(ctx context.Context, project string) error {
	return stopUIAt(ctx, uiStopOptions{address: "127.0.0.1:7470", path: runtimePath(project, "ui.pid"), timeout: 5 * time.Second, alive: processAlive, kill: killUI, wait: waitUIExit})
}

func killUI(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	defer process.Release()
	return process.Kill()
}

func waitUIExit(ctx context.Context, pid int) bool {
	for processAlive(pid) {
		if (clock{}).Wait(ctx, 100*time.Millisecond) != nil {
			return false
		}
	}
	return true
}

func stopUIAt(ctx context.Context, opts uiStopOptions) error {
	pid := readUIPID(opts.path)
	if pid <= 0 || !opts.alive(pid) {
		removeUIPID(opts.path, pid)
		return errors.New(lang.Text(lang.Current(), "실행 중인 UI 없음"))
	}
	connected := make(chan struct{}, 1)
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) {
		select {
		case connected <- struct{}{}:
		default:
		}
	}}
	requestCtx, cancel := context.WithTimeout(httptrace.WithClientTrace(ctx, trace), opts.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, "POST", "http://"+opts.address+"/ui/stop", strings.NewReader("{}"))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-connected:
			if !errors.Is(err, context.DeadlineExceeded) {
				return err
			}
		default:
			removeUIPID(opts.path, pid)
			return errors.New(lang.Text(lang.Current(), "실행 중인 UI 없음"))
		}
	} else {
		response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return fmt.Errorf("UI stop: %s", response.Status)
		}
		waitCtx, stop := context.WithTimeout(ctx, opts.timeout)
		exited := opts.wait(waitCtx, pid)
		stop()
		if exited {
			removeUIPID(opts.path, pid)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if opts.alive(pid) {
		if err := opts.kill(pid); err != nil {
			return err
		}
	}
	removeUIPID(opts.path, pid)
	return nil
}
