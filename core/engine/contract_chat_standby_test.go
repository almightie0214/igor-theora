package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

type standbyGit struct {
	Git
	entered, release, exited chan struct{}
	once, left               sync.Once
	fault                    error
}

func (g *standbyGit) BranchHead(ctx context.Context, branch string) (string, bool, error) {
	g.once.Do(func() { close(g.entered) })
	defer g.left.Do(func() { close(g.exited) })
	select {
	case <-g.release:
	case <-ctx.Done():
		return "", false, ctx.Err()
	}
	return g.Git.BranchHead(ctx, branch)
}

func (g *standbyGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	select {
	case <-g.entered:
		if g.fault != nil {
			return "", g.fault
		}
	default:
	}
	return g.Git.RemoteHead(ctx, remote, branch)
}

type standbySlots struct{}

func (standbySlots) Available() int { return 0 }
func (standbySlots) Take(int) bool  { return false }
func (standbySlots) Give(int)       {}

func TestChatStandby(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, mode := range []string{"reply", "stop", "no task slots", "missing task roles", "other provider backoff", "other provider auth", "shutdown", "dispatch error"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkChatStandby(t, mode) }))
	}
	for _, cause := range []string{"unavailable", "exhausted", "rejected", "credit", "usage_not_included"} {
		for _, kind := range []string{"input", "answer"} {
			t.Run(cause+" "+kind, fixtureBubble(func(t *testing.T) { checkChatFailureWait(t, cause, kind) }))
		}
	}
	for _, cause := range []string{"request", "failed", "incomplete"} {
		for _, kind := range []string{"input", "answer"} {
			t.Run(cause+" "+kind, fixtureBubble(func(t *testing.T) { checkChatTerminalFailure(t, cause, kind) }))
		}
	}
}

func standbyEngine(t *testing.T, mode string) (*fixture, *standbyGit) {
	f := newDesignFixture(t, nil)
	g := &standbyGit{Git: f.git, entered: make(chan struct{}), release: make(chan struct{}), exited: make(chan struct{})}
	if mode == "dispatch error" {
		g.fault = errors.New("chat dispatch head read failed")
	}
	f.e.deps.Git = g
	if mode == "no task slots" {
		f.e.deps.Slots = standbySlots{}
	}
	if mode == "missing task roles" {
		f.e.deps.Roles.Implementer, f.e.deps.Roles.Reviewer = Role{}, Role{}
	}
	if mode == "other provider backoff" {
		f.e.startAfter = f.clock.Now().Add(time.Hour)
	}
	if mode == "other provider auth" {
		f.e.authPaused, f.e.authProvider = true, "claude"
	}
	return f, g
}

func checkChatStandby(t *testing.T, mode string) {
	f, g := standbyEngine(t, mode)
	requests, cancelled := make(chan codex.Request, 8), make(chan struct{}, 8)
	answer, exit := make(chan struct{}), make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		select {
		case <-ctx.Done():
			cancelled <- struct{}{}
			if mode == "shutdown" {
				<-exit
			}
			return codex.Response{}, ctx.Err()
		case <-answer:
			return designAnswer(req, "standby answer"), nil
		}
	})
	done := make(chan error, 1)
	go func() { done <- f.e.Run(f.ctx) }()
	wantCalls := 1
	defer func() {
		f.cancel()
		close(exit)
		checkStandbyJoined(t, f, <-done, g.fault, wantCalls)
	}()
	awaitSignal(t, f.waitCtx, g.entered)
	t.Log("management entered BranchHead; accepting input while it remains blocked")
	turn := queueDesign(t, f, 0, "standby input")
	f.e.Wake()
	if mode == "dispatch error" {
		wantCalls = 0
		awaitSignal(t, f.waitCtx, g.exited)
		return
	}
	req := awaitSignal(t, f.waitCtx, requests)
	if !strings.Contains(requestText(req), "standby input") || req.Model != "designer" {
		t.Fatal("provider did not consume the accepted input", req)
	}
	for range 20 {
		f.e.Wake()
	}
	if mode == "stop" {
		stopDesign(t, f, turn)
		f.e.Wake()
		awaitSignal(t, f.waitCtx, cancelled)
	} else if mode == "shutdown" {
		f.cancel()
		awaitSignal(t, f.waitCtx, cancelled)
		awaitSignal(t, f.waitCtx, g.exited)
		select {
		case err := <-done:
			done <- err
			t.Fatal("Run returned before the held provider exited", err)
		default:
		}
		return
	} else {
		close(answer)
	}
	waitStandbyTurn(t, f, turn, mode == "stop")
	if f.provider.count("/designer") != 1 {
		t.Fatal("duplicate wake executed the same turn twice")
	}
	if mode == "stop" {
		close(answer)
	}
	next := queueDesign(t, f, turn.ChatID, "following input")
	wantCalls = 2
	f.e.Wake()
	req = awaitSignal(t, f.waitCtx, requests)
	if !strings.Contains(requestText(req), "following input") {
		t.Fatal("completed chat job was not collected", req)
	}
	waitStandbyTurn(t, f, next, false)
	select {
	case <-g.exited:
		t.Fatal("management returned before the chat finished")
	default:
	}
}

func checkStandbyJoined(t *testing.T, f *fixture, err, fault error, calls int) {
	if fault != nil {
		if !errors.Is(err, fault) || errors.Is(err, context.Canceled) {
			t.Error("chat error was masked by Run cancellation", err)
		}
	} else if !errors.Is(err, context.Canceled) {
		t.Error("Run cancellation result", err)
	}
	if !f.e.lifecycle.stopped || len(f.e.chat.designers) != 0 || f.provider.count("/designer") != calls {
		t.Error("Run did not join/collect chat jobs or duplicate wake executed a turn", f.e.lifecycle.stopped, len(f.e.chat.designers), f.provider.count("/designer"))
	}
	runs, readErr := f.db.Runs(f.waitCtx, designRef(), nil)
	if readErr != nil {
		t.Error(readErr)
	}
	for _, run := range runs {
		if run.Status == "running" {
			t.Error("Run returned before closing its chat run", run)
		}
	}
}

func waitStandbyTurn(t *testing.T, f *fixture, turn store.DesignTurn, stopped bool) {
	// The worker's completion wake follows its durable turn and run writes.
	for {
		row := readDesignTurn(t, f, turn)
		runs, err := f.db.ScreenRuns(f.waitCtx, []int64{row.RunID}, 1<<63-1)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) == 1 && runs[0].Status != "running" {
			if stopped && (row.Error != store.DesignTurnStopped || runs[0].Status != "interrupted") {
				t.Fatal(row, runs)
			}
			if !stopped && (row.Answer != "standby answer" || runs[0].Status != "succeeded") {
				t.Fatal(row, runs)
			}
			return
		}
		awaitSignal(t, f.waitCtx, f.woken)
	}
}
