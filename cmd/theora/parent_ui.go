package main

import (
	"context"
	"net/http"
	"time"
)

type parentUIOptions struct {
	address, pidPath string
	start            func(string, string, string, string) (int, func() error, error)
}

func parentUISettings(project string, opts parentOptions) *parentUIOptions {
	if opts.ui != nil {
		return opts.ui
	}
	return &parentUIOptions{address: "http://127.0.0.1:7470", pidPath: runtimePath(project, "ui.pid"), start: startConsoleProcess}
}

func startParentUI(ctx context.Context, project string, opts parentOptions) {
	ui := parentUISettings(project, opts)
	if parentUIAlive(ctx, ui) {
		return
	}
	_, wait, err := ui.start(opts.binary, "ui", project, "ui.log")
	if err != nil {
		opts.logger.Warn("UI start failed; engine will continue", "error", err)
		return
	}
	go func() { _ = wait() }()
}

func parentUIAlive(ctx context.Context, ui *parentUIOptions) bool {
	// The console port is shared: a responding console is enough even when this project's ui.pid is dead.
	resp, err := parentUIResponse(ctx, ui)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func parentUIResponse(ctx context.Context, ui *parentUIOptions) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ui.address+"/run", nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client.Do(req)
}
