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
	f.e.deps.Reload = func(context.Context) (*Settings, error) { return nil, nil }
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
}

func caseSettingsReloadRejected(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	original := f.e.settings()
	f.e.deps.Reload = func(context.Context) (*Settings, error) { return nil, errors.New("bad file") }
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
	f.e.deps.Reload = func(context.Context) (*Settings, error) { cancel(); return nil, ctx.Err() }
	if err := f.e.Tick(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if strings.Count(f.log.String(), "settings reload rejected") != 3 {
		t.Fatal(f.log.String())
	}
	f.e.deps.Reload = func(context.Context) (*Settings, error) { t.Error("reload on canceled context"); return nil, nil }
	_ = f.e.Tick(ctx)

	good := original
	good.Roles.Briefer = Role{}
	f.e.deps.Reload = func(context.Context) (*Settings, error) {
		if !f.e.mu.TryLock() {
			t.Error("reload held scheduler lock")
		} else {
			f.e.mu.Unlock()
		}
		return &good, nil
	}
	f.tick()
	if !reflect.DeepEqual(f.e.settings().Roles.Briefer, original.Roles.Maestro) {
		t.Fatal(f.e.settings())
	}
}

func useSettings(f *fixture, s Settings) {
	f.e.deps.Reload = func(context.Context) (*Settings, error) { return &s, nil }
}
