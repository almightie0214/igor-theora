package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"reflect"
	"strings"
	"testing"
)

func modelsForRun(t *testing.T, f *fixture, id int64) []string {
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var models []string
	for _, event := range events {
		if event.Kind != agent.ModelRequest {
			continue
		}
		var req codex.Request
		if err := json.Unmarshal([]byte(event.Payload), &req); err != nil {
			t.Fatal(err)
		}
		models = append(models, req.Model)
	}
	return models
}

func caseSettingsReloadNextRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	f.e.deps.Limits.MaxParallelTasks = 1
	entered, next, second := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	release := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "continue"}), nil
		}
		next <- struct{}{}
		return writeSubmit("t1.txt", "A\n"), nil
	})
	f.provider.set("t2/model-b", func(context.Context, codex.Request, int) (codex.Response, error) {
		second <- struct{}{}
		return writeSubmit("t2.txt", "B\n"), nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	s := f.e.settings()
	s.Roles.Implementer.Model, s.Limits.MaxParallelTasks = "model-b", 2
	useSettings(f, s)
	f.tick()
	awaitSignal(t, f.waitCtx, second)
	if f.task("t2").Status != graph.Running {
		t.Fatal("new slot not admitted")
	}
	logs := f.log.String()
	requireText(t, logs, `"msg":"settings reloaded"`, `"changed":["roles","limits"]`)
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { return s, 1, nil }
	f.tick()
	useSettings(f, s)
	f.tick()
	if strings.Count(f.log.String(), `"msg":"settings reloaded"`) != 1 {
		t.Fatal(f.log.String())
	}
	close(release)
	awaitSignal(t, f.waitCtx, next)
	f.done()
	a := modelsForRun(t, f, runsAt(f.runs("t1"), "implement")[0].ID)
	b := modelsForRun(t, f, runsAt(f.runs("t2"), "implement")[0].ID)
	if !reflect.DeepEqual(a, []string{"implementer", "implementer"}) || !reflect.DeepEqual(b, []string{"model-b"}) {
		t.Fatal(a, b)
	}
	t.Run("versions are tracked per engine", caseSettingsReloadVersions)
}

func caseSettingsReloadVersions(t *testing.T) {
	first, second := newFixture(t, nil, nil), newFixture(t, nil, nil)
	for _, tc := range []struct {
		version     uint64
		model, want string
	}{
		{1, "first", "first"},
		{1, "ignored", "first"},
		{2, "second", "second"},
	} {
		next := first.e.settings()
		next.Roles.Implementer.Model = tc.model
		load := func(context.Context) (Settings, uint64, error) { return next, tc.version, nil }
		for _, f := range []*fixture{first, second} {
			f.e.deps.Reload = load
			f.tick()
			if got := f.e.settings().Roles.Implementer.Model; got != tc.want {
				t.Fatalf("version %d: got %s; want %s", tc.version, got, tc.want)
			}
		}
	}
}

func caseSettingsReloadRejected(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	original := f.e.settings()
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { return Settings{}, 0, errors.New("bad file") }
	f.tick()
	bad := original
	bad.Limits.MaxRunDuration = 0
	useSettings(f, bad)
	f.tick()
	bad = original
	bad.Roles.Implementer.ContextTokens = 0
	useSettings(f, bad)
	f.tick()
	if !reflect.DeepEqual(original, f.e.settings()) || strings.Count(f.log.String(), "settings reload rejected") != 3 {
		t.Fatal(f.e.settings(), f.log.String())
	}
	ctx, cancel := context.WithCancel(f.ctx)
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { cancel(); return Settings{}, 0, ctx.Err() }
	if err := f.e.Tick(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if strings.Count(f.log.String(), "settings reload rejected") != 3 {
		t.Fatal(f.log.String())
	}
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) {
		t.Error("reload on canceled context")
		return Settings{}, 0, nil
	}
	_ = f.e.Tick(ctx)

	good := original
	good.Roles.Briefer = Role{}
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) {
		if !f.e.mu.TryLock() {
			t.Error("reload held scheduler lock")
		} else {
			f.e.mu.Unlock()
		}
		return good, 1, nil
	}
	f.tick()
	if f.e.settings().Roles.Briefer.Model != "" || !reflect.DeepEqual(readState(t, f).SetupNeeded, []string{"briefer"}) {
		t.Fatal(f.e.settings())
	}
}

func caseSettingsUnsetOpenRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	f.e.deps.Limits.MaxParallelTasks = 1
	entered := make(chan context.Context, 1)
	release := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- ctx
		select {
		case <-release:
			return writeSubmit("t1.txt", "open run\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	ctx := awaitSignal(t, f.waitCtx, entered)
	ready := f.e.settings()
	missing := ready
	missing.Roles = Roles{}
	useSettings(f, missing)
	f.tick()
	if ctx.Err() != nil || len(f.e.active) != 1 || len(f.runs("t2")) != 0 || len(readState(t, f).SetupNeeded) != 4 {
		t.Fatal("unset roles changed open run or admitted next task")
	}
	useSettings(f, ready)
	close(release)
	f.done()
}

func useSettings(f *fixture, s Settings) {
	version := f.e.settingsVersion + 1
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { return s, version, nil }
}
