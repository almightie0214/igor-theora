package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestSharedSlots(t *testing.T) {
	t.Run("simultaneous admission", slotsConcurrent)
	t.Run("groups and return wake", slotsGroups)
	t.Run("priority across projects", slotsPriority)
	t.Run("reduced limit", slotsReducedLimit)
	t.Run("engine jobs and cross-project wake", slotsEngineJobs)
}

func slotsEngineJobs(t *testing.T) {
	h, model := newHostFixture(t)
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	hostSelectedTask(t, a, "g")
	hostSelectedTask(t, b, "g")
	hostRegistry(t, a, b)
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	defer func() {
		model.stop()
		cancel()
		if err := awaitSignal(t, done); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	first, second := hostCall(t, model.calls), hostCall(t, model.calls)
	if first.CacheKey == second.CacheKey {
		t.Fatal("two projects did not occupy independent jobs")
	}
	hostSelectedTask(t, b, "waiting")
	h.Wake()
	hostRegistry(t, b)
	h.Wake()
	select {
	case <-model.cancelled:
	case <-parent.Done():
		t.Fatal("leaving task not cancelled")
	}
	h.slots.mu.Lock()
	occupied := h.slots.total()
	h.slots.mu.Unlock()
	if occupied != 2 {
		t.Fatal("a waiting candidate exceeded the shared job limit", occupied)
	}
	close(model.exit)
	third := hostCall(t, model.calls)
	if !strings.Contains(third.CacheKey, "/G-2/T-2/a1/") {
		t.Fatal("slot return did not start the other project's waiting task", third.CacheKey)
	}
}

func slotsConcurrent(t *testing.T) {
	wake := make(chan struct{}, 10)
	s := &hostSlots{limit: 2, wake: func() { wake <- struct{}{} }}
	a, b := s.project("a"), s.project("b")
	start := make(chan struct{})
	results := make(chan bool, 3)
	for _, slots := range []engine.Slots{a, a, b} {
		go func() { <-start; results <- slots.Take(1) }()
	}
	close(start)
	taken := 0
	for range 3 {
		if awaitSignal(t, results) {
			taken++
		}
	}
	if taken != 2 {
		t.Fatal("simultaneous admission exceeded the shared limit", taken)
	}
	// Reset only by returning actual owners' slots.
	s.mu.Lock()
	owned := make(map[string]int)
	for key, n := range s.used {
		owned[key] = n
	}
	s.mu.Unlock()
	for key, n := range owned {
		s.project(key).Give(n)
	}
}

func slotsGroups(t *testing.T) {
	ctx := contractContext(t)
	wake := make(chan struct{}, 10)
	s := &hostSlots{limit: 2, wake: func() { wake <- struct{}{} }}
	a, b := s.project("a"), s.project("b")
	if !a.Take(1) || b.Take(2) || b.Available() != 1 {
		t.Fatal("comparison acquired a partial reservation")
	}
	if !b.Take(1) || a.Available() != 1 {
		t.Fatal("own occupancy excluded from project admission limit")
	}
	a.Give(1)
	select {
	case <-wake:
		if !b.Take(1) {
			t.Fatal("waiting project did not acquire returned slot")
		}
	case <-ctx.Done():
		t.Fatal("slot return did not wake projects")
	}
	b.Give(2)
}

func slotsReducedLimit(t *testing.T) {
	s := &hostSlots{limit: 2}
	a, b := s.project("a"), s.project("b")
	a.Take(1)
	b.Take(1)
	s.setLimit(1)
	if a.Take(1) || a.Available() != 0 {
		t.Fatal("lowered limit admitted another job")
	}
	a.Give(1)
	b.Give(1)
}

func slotsPriority(t *testing.T) {
	h, model := newHostFixture(t)
	ctx := contractContext(t)
	a, b := hostEntry(t, "one"), hostEntry(t, "two")
	lowKey := fmt.Sprintf("project:%x/G-1/T-1/", sha256.Sum256([]byte(strings.ToLower(a.Path))))
	provider := &slotModel{model: model, held: make(chan hostRequest, 10), release: make(chan struct{}), lowKey: lowKey}
	build := h.build
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, close, err := build(ctx, cfg, logger)
		deps.Git = hostFinishGit{hostGit: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}}
		deps.Provider = provider
		return deps, close, err
	}
	hostSelectedTask(t, a, "low")
	hostSelectedTask(t, b, "g")
	hostRegistry(t, a, b)
	startHostFixture(t, h, model)
	release := sync.OnceFunc(func() { close(provider.release) })
	t.Cleanup(release)
	first, second := hostHeld(t, ctx, provider.held), hostHeld(t, ctx, provider.held)
	low, other := first, second
	if strings.Contains(second.request.CacheKey, lowKey) {
		low, other = second, first
	}
	hostSelectedTask(t, a, "waiting")
	hostSelectedTask(t, a, "high")
	s, err := store.Open(filepath.Join(a.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	before, err := s.TaskExecution(ctx, ref)
	designOK(t, err)
	otherStore, err := store.Open(filepath.Join(b.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer otherStore.Close()
	otherRef := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	otherBefore, err := otherStore.TaskExecution(ctx, otherRef)
	designOK(t, err)
	control, err := s.ExecutionControl(ctx)
	designOK(t, err)
	_, err = s.SetGoalPriority(ctx, []string{"G-3"}, control.Generation)
	designOK(t, err)
	project := h.projects[strings.ToLower(a.Path)]
	designOK(t, project.engine.Tick(ctx))
	assertHostHeld(t, ctx, s, ref, low.ctx, before)
	assertHostHeld(t, ctx, otherStore, otherRef, other.ctx, otherBefore)
	h.slots.mu.Lock()
	occupied := h.slots.total()
	h.slots.mu.Unlock()
	if occupied != 2 {
		t.Fatal("shared occupancy changed", occupied)
	}
	release()
	started := hostHeld(t, ctx, provider.held)
	if !strings.Contains(started.request.CacheKey, "/G-3/T-3/") {
		t.Fatal("high priority task did not get the returned slot", started.request.CacheKey)
	}
	task, err := s.Task(ctx, ref)
	designOK(t, err)
	if task.Status != graph.Done || task.Attempt != 1 {
		t.Fatal("natural completion did not finish the same attempt", task)
	}
	assertHostHeld(t, ctx, otherStore, otherRef, other.ctx, otherBefore)
	waiting, err := s.Task(ctx, graph.TaskRef{GoalID: "G-2", ID: "T-2"})
	designOK(t, err)
	if waiting.Status == graph.Running || waiting.Attempt != 0 {
		t.Fatal("lower priority candidate started first", waiting)
	}
	h.slots.mu.Lock()
	occupied = h.slots.total()
	h.slots.mu.Unlock()
	if occupied != 2 {
		t.Fatal("returned slot was not acquired", occupied)
	}
}

type hostRequest struct {
	request codex.Request
	ctx     context.Context
}

type slotModel struct {
	model   *hostModel
	held    chan hostRequest
	release chan struct{}
	lowKey  string
}

func (p *slotModel) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	if strings.Contains(req.CacheKey, p.lowKey) && strings.HasSuffix(req.CacheKey, "/reviewer") {
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "submit_review", CallID: "review", Arguments: `{"verdict":"pass","findings":[],"summary":"checked","prior":[]}`}}}, nil
	}
	select {
	case p.held <- hostRequest{request: req, ctx: ctx}:
	case <-ctx.Done():
		return codex.Response{}, ctx.Err()
	}
	if !strings.Contains(req.CacheKey, p.lowKey) {
		return p.model.Complete(ctx, req)
	}
	select {
	case <-p.release:
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "submit", CallID: "submit", Arguments: `{"summary":"complete","tests_run":[]}`}}}, nil
	case <-ctx.Done():
		return codex.Response{}, ctx.Err()
	}
}

func hostHeld(t *testing.T, ctx context.Context, requests <-chan hostRequest) hostRequest {
	t.Helper()
	select {
	case request := <-requests:
		return request
	case <-ctx.Done():
		t.Fatal("provider request did not arrive", ctx.Err())
		return hostRequest{}
	}
}

func assertHostHeld(t *testing.T, ctx context.Context, s *store.Store, ref graph.TaskRef, work context.Context, before store.TaskExecution) {
	task, err := s.Task(ctx, ref)
	designOK(t, err)
	runs, err := s.Runs(ctx, ref, nil)
	designOK(t, err)
	selection, err := s.TaskExecution(ctx, ref)
	designOK(t, err)
	if work.Err() != nil || task.Status != graph.Running || task.Attempt != 1 || selection != before || !selection.Selected || len(runs) == 0 || runs[len(runs)-1].Stage != "implement" || runs[len(runs)-1].Status != "running" {
		t.Fatal("priority changed running work", task, runs, before, selection, work.Err())
	}
}

type hostFinishGit struct{ hostGit }

func (g hostFinishGit) Bind(context.Context, string) (engine.Git, error) { return g, nil }
func (g hostFinishGit) SubmitTree(context.Context, string, string) (string, []string, error) {
	return "candidate", nil, nil
}
func (g hostFinishGit) StageFiles(context.Context, string, string) ([]string, error) { return nil, nil }
func (g hostFinishGit) TreeChanges(context.Context, string, string) ([]string, error) {
	return nil, nil
}
func (g hostFinishGit) RestoreTree(context.Context, string, string) ([]string, error) {
	return nil, nil
}
func (g hostFinishGit) Capture(context.Context, string, gitops.Message) (string, error) {
	return "candidate", nil
}
func (g hostFinishGit) DiffStat(context.Context, string, string) ([]byte, error) { return nil, nil }
func (g hostFinishGit) ChangedFiles(_ context.Context, from, to string) ([]string, error) {
	if from == to {
		return nil, nil
	}
	return []string{"low.txt"}, nil
}
func (g hostFinishGit) PushCommit(context.Context, string, string, string) error { return nil }
