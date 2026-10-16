package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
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
	// The console port is shared across projects. A responding console is
	// enough even when this project's ui.pid belongs to no running process.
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

// A shared preparation console can outlive its parent. Do not activate beneath
// it: that process cannot participate in the new control lock or reject halt.
func checkParentUIExecution(ctx context.Context, project string, opts parentOptions) error {
	ui := parentUISettings(project, opts)
	address, err := url.Parse(ui.address)
	if err != nil {
		return fmt.Errorf("parse shared UI address: %w", err)
	}
	if address.Scheme != "http" || address.Host == "" {
		return fmt.Errorf("invalid shared UI address %q", ui.address)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A successful bind establishes absence without platform-specific socket
	// error codes. Failure is not absence: even an unresponsive listener must
	// pass the capability check before the database can change.
	if listener, err := net.Listen("tcp", address.Host); err == nil {
		return listener.Close()
	}
	resp, err := parentUIResponse(ctx, ui)
	if err != nil {
		return fmt.Errorf("cannot verify shared UI execution control; restart UI with the supported binary before theora run: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Theora-Execution-Control") != "1" {
		return fmt.Errorf("shared UI requires restart with the supported binary before theora run (execution control 1 required)")
	}
	return nil
}
