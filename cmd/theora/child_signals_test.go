package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRunChildStopsOnStopFile(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	role := engine.Role{ContextTokens: 1000}
	cfg := config.Default(dir, config.DefaultRoles(dir))
	ticks := make(chan struct{}, 16)
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: tellScript(nil), Clock: wakeClock{}, Limits: engineLimits(cfg), ProjectPath: dir, Branch: "main", Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}, AfterTick: func() { ticks <- struct{}{} }}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serveChild(ctx, dir, deps, port, nil, nil) }()
	awaitSignal(t, ticks)
	if err := writeRuntimeSignal(dir, "stop"); err != nil {
		t.Fatal(err)
	}
	connectWake(port.listener.Addr().String())
	select {
	case err := <-done:
		code, err := runChild(context.Background(), dir, err)
		if code != 0 || err != nil {
			t.Fatal(code, err)
		}
	case <-ctx.Done():
		t.Fatal("child did not stop on wake")
	}
	// A supervising parent sees the same normal exit and does not relaunch.
	opts := parentTestOptions("unused", io.Discard, io.Discard)
	if err := os.Remove(runtimePath(dir, "stop")); err != nil {
		t.Fatal(err)
	}
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) { calls++; return 0, nil }
	code, err := runParent(context.Background(), cfg, nil, opts)
	if code != 0 || err != nil || calls != 1 {
		t.Fatal(code, err, calls)
	}
}

func TestRunChildQuotaRefresh(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	for _, name := range []string{"codex", "claude"} {
		writeTestFile(t, authPath(dir, name), `{}`)
	}
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	wake, accepted := quotaListener(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release, checked := make(chan struct{}), make(chan struct{}), make(chan struct{}, 16)
	calls := []string{}
	signals := &childSignals{ctx: ctx, cancel: cancel, project: dir, wake: wake, store: s, now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }}
	signals.query = func(ctx context.Context, name string) (codex.Quota, error) {
		calls = append(calls, name)
		if name == "codex" {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Quota{}, ctx.Err()
			}
			return codex.Quota{Plan: "plus"}, nil
		}
		return codex.Quota{}, errors.New("safe\nerror")
	}
	go port.serve(func() { signals.check(); checked <- struct{}{} })
	defer port.close()
	defer signals.close()
	if err := writeRuntimeSignal(dir, "quota"); err != nil {
		t.Fatal(err)
	}
	connectWake(port.listener.Addr().String())
	awaitSignal(t, checked)
	awaitSignal(t, entered)
	if _, err := os.Stat(runtimePath(dir, "quota")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := writeRuntimeSignal(dir, "quota"); err != nil {
		t.Fatal(err)
	}
	connectWake(port.listener.Addr().String())
	awaitSignal(t, checked)
	if _, err := os.Stat(runtimePath(dir, "quota")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	close(release)
	awaitSignal(t, accepted)
	signals.mu.Lock()
	done := signals.done
	signals.mu.Unlock()
	awaitSignal(t, done)
	if !reflect.DeepEqual(calls, []string{"codex", "claude"}) {
		t.Fatal(calls)
	}
	rows, err := s.Quotas(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	if rows[0].Provider != "claude" || rows[0].Error != "safe error" || rows[1].Plan != "plus" {
		t.Fatal(rows)
	}
	select {
	case <-accepted:
		t.Fatal("extra completion wake")
	default:
	}
	// Cancellation must reach a running query, and close must join it.
	entered = make(chan struct{})
	signals.query = func(ctx context.Context, name string) (codex.Quota, error) {
		close(entered)
		<-ctx.Done()
		return codex.Quota{}, ctx.Err()
	}
	if err := writeRuntimeSignal(dir, "quota"); err != nil {
		t.Fatal(err)
	}
	connectWake(port.listener.Addr().String())
	awaitSignal(t, checked)
	awaitSignal(t, entered)
	signals.close()
}
