package engine

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func useSettings(f *fixture, s Settings) {
	f.e.deps.Reload = func(context.Context) (*Settings, error) { return &s, nil }
}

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

func TestSettingsReloadNextRun(t *testing.T) {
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
	awaitSignal(t, entered)
	s := f.e.settings()
	s.Roles.Implementer.Model, s.Limits.MaxParallelTasks = "model-b", 2
	useSettings(f, s)
	f.tick()
	awaitSignal(t, second)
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
	awaitSignal(t, next)
	f.done()
	a := modelsForRun(t, f, runsAt(f.runs("t1"), "implement")[0].ID)
	b := modelsForRun(t, f, runsAt(f.runs("t2"), "implement")[0].ID)
	if !reflect.DeepEqual(a, []string{"implementer", "implementer"}) || !reflect.DeepEqual(b, []string{"model-b"}) {
		t.Fatal(a, b)
	}
}

func TestSettingsReloadBabysitter(t *testing.T) {
	t.Parallel()
	for _, variant := range gitVariantRows("TestSettingsReloadBabysitter") {
		t.Run(variant.name, func(t *testing.T) {
			if strings.HasPrefix(variant.name, "snapshot ") {
				settingsWatchSnapshot(t, variant.name == "snapshot off", variant.maker())
				return
			}
			t.Parallel()
			enabled := variant.name == "enable"
			f := configureWatchFixture(t, variant.maker()(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil))
			f.e.deps.Limits.MaxParallelTasks = 1
			if enabled {
				f.e.deps.Roles.Babysitter = Role{}
			}
			entered, release := make(chan struct{}, 1), make(chan struct{})
			f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				entered <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
				return writeSubmit("t1.txt", "first\n"), nil
			})
			f.provider.set("t2/babysitter", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("ok", map[string]any{})), nil
			})
			f.tick()
			awaitSignal(t, entered)
			s := f.e.settings()
			if enabled {
				s.Roles.Babysitter = f.deps.Roles.Babysitter
			} else {
				s.Roles.Babysitter = Role{}
			}
			useSettings(f, s)
			f.tick()
			close(release)
			f.done()
			rows := watchRows(t, f)
			if enabled {
				if len(rows) != 1 || f.provider.count("t1/babysitter") != 0 || f.provider.count("t2/babysitter") != 1 {
					t.Fatal(rows)
				}
			} else if len(rows) != 0 {
				t.Fatal(rows)
			}
		})
	}
}

func settingsWatchSnapshot(t *testing.T, disable bool, makeFixture fixtureMaker) {
	f := configureWatchFixture(t, makeFixture(t, oneTask(), nil))
	a := watchAttempt(t, f)
	f.provider.set("t1/babysitter", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ok", map[string]any{})), nil
	})
	f.provider.set("t1/watch-b", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ok", map[string]any{})), nil
	})
	watch := f.e.agentSpec(f.ctx, a, "implementer").Watch
	f.e.afterWatchCheck = func() {
		s := f.e.settings()
		if disable {
			s.Roles.Babysitter = Role{}
		} else {
			s.Roles.Babysitter.Model = "watch-b"
		}
		useSettings(f, s)
		f.e.reloadSettings(f.ctx)
	}
	if _, err := watch(f.ctx, "first_write", "trace"); err != nil {
		t.Fatal(err)
	}
	f.e.afterWatchCheck = nil
	if _, err := watch(f.ctx, "budget_33", "trace"); err != nil {
		t.Fatal(err)
	}
	rows := watchRows(t, f)
	if len(rows) == 0 || !reflect.DeepEqual(modelsForRun(t, f, rows[0].ID), []string{"babysitter"}) {
		t.Fatal(rows)
	}
	if disable {
		if len(rows) != 1 {
			t.Fatal(rows)
		}
	} else if len(rows) != 2 || !reflect.DeepEqual(modelsForRun(t, f, rows[1].ID), []string{"watch-b"}) {
		t.Fatal(rows)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsReloadRunAllow(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	x, y := [][]string{childArgs("pass")}, [][]string{childArgs("fail")}
	f.e.deps.RunAllow = x
	f.e.deps.Limits.MaxFixRounds = 1
	entered, release := make(chan struct{}, 1), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return response(toolCall("run", map[string]any{"argv": x[0]})), nil
		case 1:
			if !strings.Contains(req.Items[len(req.Items)-1].Output, "[exit 0]") {
				t.Error("open spec lost original run_allow", req.Items[len(req.Items)-1].Output)
			}
			return writeSubmit("t1.txt", "first\n"), nil
		case 2:
			packet := req.Items[0].Text
			want, _ := json.Marshal(y[0])
			if !strings.Contains(packet, string(want)) {
				t.Errorf("next attempt packet lacks new list: %s", packet)
			}
			return response(toolCall("run", map[string]any{"argv": y[0]})), nil
		default:
			if !strings.Contains(req.Items[len(req.Items)-1].Output, "[exit 1]") {
				t.Error("next attempt spec lacks new list", req.Items[len(req.Items)-1].Output)
			}
			return writeSubmit("t1.txt", "second\n"), nil
		}
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			// Reviewer has no run tool, so inspect the spec at this real stage boundary.
			row := runsAt(f.runs("t1"), "review")[0]
			a := &attemptState{task: f.task("t1"), stage: "review", round: row.Round, runID: row.ID, worktree: row.Worktree, base: row.BaseCommit}
			if spec := f.e.agentSpec(f.ctx, a, "reviewer"); !reflect.DeepEqual(spec.RunAllow, y) {
				t.Error("review kept old run_allow", spec.RunAllow)
			}
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.tick()
	awaitSignal(t, entered)
	s := f.e.settings()
	s.RunAllow = y
	useSettings(f, s)
	f.tick()
	close(release)
	f.done()
	if f.task("t1").Attempt != 2 {
		t.Fatal(f.task("t1"))
	}
	requireText(t, f.log.String(), `"changed":["run_allow"]`)
}

func TestSettingsReloadRejected(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	original := f.e.settings()
	f.e.deps.Reload = func(context.Context) (*Settings, error) { return nil, errors.New("bad file") }
	f.tick()
	bad := original
	bad.Limits.TickInterval = 0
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
	// Reload is outside the scheduler lock; normalization matches New.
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
