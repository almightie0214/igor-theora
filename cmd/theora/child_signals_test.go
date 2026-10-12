package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
	code, err := runParent(context.Background(), cfg, []string{"run", "--child"}, opts)
	if code != 0 || err != nil || calls != 1 {
		t.Fatal(code, err, calls)
	}
}

func TestChildHaltRestartsInto(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	t.Run("consume", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		signals := &childSignals{project: dir, ctx: ctx, cancel: cancel}
		if err := writeRuntimeSignal(dir, "halt"); err != nil {
			t.Fatal(err)
		}
		signals.check()
		if ctx.Err() != context.Canceled || !signals.halted {
			t.Fatal(ctx.Err(), signals.halted)
		}
		if _, err := os.Stat(runtimePath(dir, "halt")); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	})
	binary := runtimePath(dir, "self.exe")
	writeTestFile(t, binary, "executable fixture")
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	role := engine.Role{ContextTokens: 1000}
	cfg := config.Default(dir, config.DefaultRoles(dir))
	var log bytes.Buffer
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: tellScript(nil), Clock: wakeClock{}, Limits: engineLimits(cfg), ProjectPath: dir, Branch: "main", Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}, Logger: slog.New(slog.NewTextHandler(&log, nil))}
	for _, tc := range []struct {
		path string
		code int
	}{{binary, 3}, {filepath.Join(dir, "outside.exe"), 1}} {
		t.Run(fmt.Sprint(tc.code), func(t *testing.T) {
			writeTestFile(t, tc.path, "executable fixture")
			port, err := openWakePort("127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			if err := writeRuntimeSignal(dir, "halt"); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err = serveChild(ctx, dir, deps, port, nil, nil, func() (string, error) { return tc.path, nil })
			cancel()
			if tc.code == 3 {
				var restart *engine.ErrRestartInto
				if !errors.As(err, &restart) || restart.Binary != tc.path {
					t.Fatal(err)
				}
			}
			code, cause := runChild(context.Background(), dir, err)
			if code != tc.code {
				t.Fatal(code, cause)
			}
			if tc.code == 3 {
				if cause != nil {
					t.Fatal(cause)
				}
				data, err := os.ReadFile(runtimePath(dir, "next"))
				if err != nil || string(data) != binary {
					t.Fatal(string(data), err)
				}
				if err := os.Remove(runtimePath(dir, "next")); err != nil {
					t.Fatal(err)
				}
			} else {
				if !strings.Contains(log.String(), "WARN") || !strings.Contains(log.String(), "halt binary outside runtime") {
					t.Fatal(log.String())
				}
				if _, err := os.Stat(runtimePath(dir, "next")); !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
		})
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
