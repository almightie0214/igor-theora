package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
)

type hostPrepareGit struct {
	hostGit
	entered chan struct{}
	release chan struct{}
}

func (g hostPrepareGit) AddWorktree(ctx context.Context, path, branch, base string) error {
	close(g.entered)
	select {
	case <-g.release:
		return g.hostGit.AddWorktree(ctx, path, branch, base)
	case <-ctx.Done():
		return ctx.Err()
	}
}

type hostSwitchWriter struct {
	logs   *hostLogBuffer
	checks chan []any
}

func (w *hostSwitchWriter) Write(data []byte) (int, error) {
	n, err := w.logs.Write(data)
	var row struct {
		Message  string `json:"msg"`
		Verdicts []any  `json:"verdicts"`
	}
	if json.Unmarshal(data, &row) == nil && row.Message == "switch check" {
		w.checks <- row.Verdicts
	}
	return n, err
}

func hostAwaitVerdicts(t *testing.T, ctx context.Context, checks <-chan []any, want []any) {
	t.Helper()
	for {
		select {
		case got := <-checks:
			if reflect.DeepEqual(got, want) {
				return
			}
		case <-ctx.Done():
			t.Fatal("host did not observe project safety", want)
		}
	}
}

func hostLastProjectEvent(t *testing.T) {
	h, model := newHostFixture(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	entries := []projectEntry{hostEntry(t, "one"), hostEntry(t, "two")}
	hostRegistry(t, entries...)
	designOK(t, h.loadSettings(ctx))
	blocked := make([]hostPrepareGit, 0, len(entries))
	for _, entry := range entries {
		hostSelectedTask(t, entry, "g")
		key := strings.ToLower(entry.Path)
		h.include(ctx, key, entry)
		p := h.projects[key]
		g := hostPrepareGit{hostGit: p.deps.Git.(hostGit), entered: make(chan struct{}), release: make(chan struct{})}
		p.deps.Git = g
		p.engine = engine.New(p.deps)
		blocked = append(blocked, g)
	}
	writer := &hostSwitchWriter{logs: model.logs, checks: make(chan []any, 100)}
	h.replace.logger = slog.New(slog.NewJSONHandler(writer, nil))
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h.clock = chatWriteClock{at: start.Add(24 * time.Hour)}
	h.replace.now = func() time.Time { return start }
	done, joined := make(chan error, 1), make(chan struct{})
	go func() { defer close(joined); done <- h.Run(ctx) }()
	defer func() { cancel(); model.stop(); awaitSignal(t, joined) }()
	releases := make([]func(), len(blocked))
	for i, g := range blocked {
		releases[i] = sync.OnceFunc(func() { close(g.release) })
		defer releases[i]()
	}
	for _, g := range blocked {
		awaitSignal(t, g.entered)
	}
	h.replace.mu.Lock()
	h.replace.offer("next")
	h.replace.now = h.clock.Now
	h.replace.mu.Unlock()
	h.signal()
	hostAwaitVerdicts(t, ctx, writer.checks, []any{"unsafe", "unsafe"})
	releases[0]()
	hostCall(t, model.calls)
	hostAwaitVerdicts(t, ctx, writer.checks, []any{"safe", "unsafe"})
	releases[1]()
	model.stop()
	select {
	case err := <-done:
		var restart *engine.ErrRestartInto
		if !errors.As(err, &restart) {
			t.Fatal("last safe project event did not switch", err)
		}
	case <-ctx.Done():
		t.Fatal("host required another wake after its last project became safe")
	}
	rows := model.logs.records(t)
	hostLogIndex(t, rows, -1, map[string]any{"msg": "switch decided", "head": "next", "projects": []any{entries[0].Path, entries[1].Path}})
}

func hostReadyState(t *testing.T) {
	h, _ := newHostFixture(t)
	h.replace.mu.Lock()
	h.replace.offer("next")
	h.replace.mu.Unlock()
	h.stateMu.Lock()
	err := h.writeStateLocked()
	h.stateMu.Unlock()
	designOK(t, err)
	state, err := readEngineState()
	designOK(t, err)
	var rebuild map[string]any
	designOK(t, json.Unmarshal(state["rebuild"], &rebuild))
	if rebuild["stage"] != "ready" || rebuild["head"] != "next" || rebuild["at"] == nil || len(rebuild) != 3 {
		t.Fatal("ready observation must contain stage, head, and time only", rebuild)
	}
}

func hostExternalPendingSource(t *testing.T) {
	h, _ := newHostBuildFixture(t)
	logs := &hostLogBuffer{}
	h.replace.logger = logs.logger()
	ctx := contractContext(t)
	designOK(t, h.loadSettings(ctx))
	entry := hostEntry(t, "source")
	key := strings.ToLower(entry.Path)
	h.order = []string{key}
	h.include(ctx, key, entry)
	h.chooseSource(ctx)
	p := h.projects[key]
	started, release, published := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	p.deps.AfterWake = func() { published <- struct{}{} }
	p.deps.BuildCommand = func(ctx context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] != "go" {
			return gate.CommandResult{Stdout: []byte(strings.Repeat("b", 40))}, nil
		}
		close(started)
		select {
		case <-release:
			return gate.CommandResult{}, os.WriteFile(h.binary+".build", []byte("source image"), 0600)
		case <-ctx.Done():
			return gate.CommandResult{}, ctx.Err()
		}
	}
	p.engine = engine.New(p.deps)
	h.binaryRevision = readCandidateFixture
	external := strings.Repeat("c", 40)
	writeTestFile(t, h.binary+".new", external)
	h.checkCandidate(ctx)
	if !h.replace.project("").Pending() {
		t.Fatal("external candidate did not establish a pending switch")
	}
	ready, err := h.replace.decide(ctx, h.switchProjects())
	designOK(t, err)
	if ready {
		t.Fatal("external offer skipped unprocessed source changes")
	}
	awaitSignal(t, started)
	if readFileString(t, h.binary+".new") != external {
		t.Fatal("pending build discarded the external candidate")
	}
	unblock()
	awaitSignal(t, published)
	ready, err = h.replace.decide(ctx, h.switchProjects())
	designOK(t, err)
	if !ready || h.replace.head != strings.Repeat("b", 40) || readFileString(t, h.binary+".new") != "source image" {
		t.Fatal("completed source build did not supersede the external offer", ready, h.replace.head)
	}
	hostLogIndex(t, logs.records(t), -1, map[string]any{"msg": "switch decided", "head": strings.Repeat("b", 40)})
}
