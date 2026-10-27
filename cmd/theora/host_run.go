package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

const errEngineRunning runConfigurationFault = "엔진이 이미 실행 중이다"

type runSettingsError struct{ error }

func (e runSettingsError) Unwrap() error { return e.error }

func lockEngineFile(name string) (func() error, error) {
	home, err := engineRoot()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, ".theora", "data", name+".lock")
	release, acquired, err := codex.TryLockFile(path)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, errEngineRunning
	}
	return release, nil
}

func runHost(ctx context.Context, a arguments, logger *slog.Logger) (err error) {
	release, err := lockEngineFile("engine")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	root, err := engineRoot()
	if err != nil {
		return err
	}
	if a.coldStart != 0 {
		parent, err := readParentState()
		if err != nil {
			return err
		}
		if parent.PID != a.coldStart || parent.ColdStart != a.coldStart {
			return errors.New(lang.Text(lang.Current(), "냉기동 부모 pid가 일치하지 않습니다"))
		}
	}
	h, err := newEngineHost(logger)
	if err != nil {
		return err
	}
	h.binary, h.coldStart, h.startAll = a.binary, a.coldStart, a.start
	port, _, err := openExecutionPort(ctx, root, []string{a.wakeAt})
	if err != nil {
		return errors.Join(err, h.quota.Close())
	}
	defer port.listener.Close()
	remove, err := publishExecutionEndpoint(port)
	if err != nil {
		return errors.Join(err, h.quota.Close())
	}
	defer func() { err = errors.Join(err, remove()) }()
	return serveHost(ctx, h, port)
}

func serveHost(ctx context.Context, h *engineHost, port *wakePort) error {
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ticker := time.NewTicker(portalPollInterval)
	defer ticker.Stop()
	h.signals = &childSignals{logger: h.logger, project: filepath.Dir(h.home), parent: parent, ctx: ctx, cancel: cancel, store: h.quota, query: h.provider.quota, now: time.Now, wakeup: make(chan struct{}, 1), ticks: ticker.C}
	h.signals.start()
	h.judgeReads = make(chan chan judgeReading)
	port.judge = func() judgeReading { return h.readJudge(ctx) }
	go port.serve(func() { h.signals.check(); h.Wake() })
	defer port.close()
	h.signals.check()
	err := h.Run(ctx)
	stopped := ctx.Err() != nil
	cancel()
	if errors.Is(err, context.Canceled) && stopped {
		return nil
	}
	return err
}

func (h *engineHost) handleWake(ctx context.Context) error {
	if h.signals.takeReplace() {
		h.checkCandidate(ctx)
	}
	clear(h.failed)
	return h.refresh(ctx)
}

func (h *engineHost) startupGoal(ctx context.Context) {
	parent, err := readParentState()
	if err != nil {
		h.logger.Warn("read replacement startup failure", "error", err)
		return
	}
	if parent.ReplaceFailed == nil {
		return
	}
	key := h.replace.source
	if p := h.projects[key]; p != nil && p.left == nil {
		if err := childStartupGoal(ctx, p.entry.Path, h.revision(), p.deps.Git); err != nil {
			h.logger.Warn("register replacement startup Goal", "error", err)
		}
		p.engine.Wake()
		return
	}
	h.logger.Warn("replacement startup Goal has no available source project")
}
