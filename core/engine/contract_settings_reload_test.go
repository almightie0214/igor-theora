package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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
	t.Run("unset roles keep open run", caseSettingsUnsetOpenRun)
	t.Run("opened model stage snapshot", caseSettingsStageSnapshot)
	t.Run("opened background snapshot", caseSettingsBackgroundSnapshot)
	t.Run("design provider snapshot", caseSettingsDesignerSnapshot)
	t.Run("cause child waits for setup", caseSettingsCauseWait)
	t.Run("cause child start snapshot", caseSettingsCauseSnapshot)
	t.Run("cause child rejected version", func(t *testing.T) { caseSettingsChildRejection(t, true) })
	t.Run("delegate rejected version", func(t *testing.T) { caseSettingsChildRejection(t, false) })
	t.Run("delegate waits for setup", caseSettingsLaneWait)
}

func caseSettingsLaneWait(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	entered, waiting, unexpected := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	selected := make(chan codex.Request, 1)
	release := make(chan struct{})
	f.e.afterSetupWait = func() { waiting <- struct{}{} }
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if laneRequestIndex(req) > 0 {
			unexpected <- struct{}{}
			return writeSubmit("left.txt", "wrong lane settings\n"), nil
		}
		if n == 0 {
			entered <- struct{}{}
			select {
			case <-release:
				return response(toolCall("delegate", map[string]any{"lanes": laneInputs()[:1]})), nil
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return writeSubmit("t1.txt", "parent snapshot\n"), nil
	})
	f.provider.set("t1/lane-after-setup", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		selected <- req
		return writeSubmit("left.txt", "new lane settings\n"), nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	ready := f.e.settings()
	missing := ready
	missing.Roles.Reviewer = Role{}
	useSettings(f, missing)
	f.tick()
	close(release)
	select {
	case <-waiting:
	case <-unexpected:
		t.Fatal("delegate opened a child while setup was needed")
	case <-f.waitCtx.Done():
		t.Fatal("delegate did not wait for setup", f.log.String())
	}
	parent := runsAt(f.runs("t1"), "implement")[0].ID
	if children := laneRows(t, f, parent); len(children) != 0 {
		t.Fatal("lane run opened before setup", children)
	}
	ready.Roles.Implementer = Role{Provider: "claude", Model: "lane-after-setup", Effort: "high", ContextTokens: 500000}
	useSettings(f, ready)
	f.done()
	req := awaitSignal(t, f.waitCtx, selected)
	if req.Provider != "claude" || req.Model != "lane-after-setup" || req.ContextTokens != 500000 {
		t.Fatal("delegate used parent settings instead of its start snapshot", req)
	}
	assertRequestVersion(t, req, 2)
	if rows := laneRows(t, f, parent); len(rows) != 1 || rows[0].Status != "succeeded" {
		t.Fatal("configured lane did not finish", rows)
	}
}

func caseSettingsCauseWait(t *testing.T) {
	f := newCauseFixture(t)
	checks := 0
	installCauseReview(t, f, "resolved", &checks)
	entered, waiting, unexpected := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	release := make(chan struct{})
	f.e.afterSetupWait = func() { waiting <- struct{}{} }
	f.provider.set("t1/", func(context.Context, codex.Request, int) (codex.Response, error) {
		unexpected <- struct{}{}
		return codex.Response{}, errors.New("unset cause model reached provider")
	})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		entered <- struct{}{}
		select {
		case <-release:
			return response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "fixed\n"}), causeSubmit("fixed")), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	ready := f.e.settings()
	missing := ready
	missing.Roles.Reviewer = Role{}
	useSettings(f, missing)
	f.tick()
	close(release)
	select {
	case <-waiting:
	case <-unexpected:
		t.Fatal("cause child opened with an unset reviewer")
	case <-f.waitCtx.Done():
		t.Fatal("cause child did not wait for setup", f.log.String())
	}
	if children := causeChildren(t, f); len(children) != 0 {
		t.Fatal("cause run opened before setup", children)
	}
	useSettings(f, ready)
	f.done()
	children := causeChildren(t, f)
	if checks != 1 || len(children) != 1 || children[0].Status != "succeeded" {
		t.Fatal("configured cause check did not finish", checks, children)
	}
}

func caseSettingsChildRejection(t *testing.T, cause bool) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed=%t", changed), func(t *testing.T) {
			f := newCauseFixture(t)
			a := laneAttempt(t, f)
			entered, release := make(chan struct{}, 1), make(chan struct{})
			role := "implementer"
			if cause {
				role = "reviewer"
				a.round, a.findings = 2, causeFindings()
				a.feedback = agent.BuildRoundMessage(2, "", a.findings)
			}
			f.provider.set("t1/"+role, func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				entered <- struct{}{}
				select {
				case <-release:
					return codex.Response{}, &codex.ErrProviderRejected{Status: 400, Body: "denied"}
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
			})
			done := make(chan error, 1)
			if cause {
				go func() {
					_, err := f.e.checkCause(f.ctx, a, agent.Submit{Dispositions: []agent.Disposition{{Finding: 1, Action: "fixed"}}}, a.base)
					done <- err
				}()
			} else {
				if _, err := f.e.delegate(f.ctx, a, laneInputs()[:1], f.e.settings()); err != nil {
					t.Fatal(err)
				}
				go func() { _, err := joinLanes(f.waitCtx, a); done <- err }()
			}
			awaitSignal(t, f.waitCtx, entered)
			if changed {
				next := f.e.settings()
				next.Roles.Implementer.Model = "new-model"
				useSettings(f, next)
				f.e.reloadSettings(f.ctx)
			}
			close(release)
			if err := awaitSignal(t, f.waitCtx, done); err != nil {
				t.Fatal(err)
			}
			if f.e.authPaused == changed || f.e.canStart() != changed {
				t.Fatal("child rejection used the wrong settings version", changed)
			}
		})
	}
}

type causeSnapshotGit struct {
	Git
	entered chan struct{}
	release <-chan struct{}
}

func (g causeSnapshotGit) DiffStat(ctx context.Context, base, head string) ([]byte, error) {
	select {
	case g.entered <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-g.release:
		return g.Git.DiffStat(ctx, base, head)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func caseSettingsCauseSnapshot(t *testing.T) {
	f := newCauseFixture(t)
	a := laneAttempt(t, f)
	a.round = 2
	a.findings = causeFindings()
	a.feedback = agent.BuildRoundMessage(2, "", a.findings)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	f.e.deps.Git = causeSnapshotGit{Git: f.e.deps.Git, entered: entered, release: release}
	selected := make(chan codex.Request, 1)
	for _, model := range []string{"reviewer", "changed-reviewer"} {
		f.provider.set("t1/"+model, func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			selected <- req
			return causeReply(true), nil
		})
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.e.checkCause(f.ctx, a, agent.Submit{Dispositions: []agent.Disposition{{Finding: 1, Action: "fixed"}}}, a.base)
		done <- err
	}()
	awaitSignal(t, f.waitCtx, entered)
	if children := causeChildren(t, f); len(children) != 1 || children[0].Status != "running" {
		t.Fatal("cause run was not opened before spec preparation", children)
	}
	next := f.e.settings()
	next.Roles.Reviewer = Role{Provider: "claude", Model: "changed-reviewer", ContextTokens: 500000}
	useSettings(f, next)
	f.e.reloadSettings(f.ctx)
	close(release)
	req := awaitSignal(t, f.waitCtx, selected)
	if req.Provider != "codex" || req.Model != "reviewer" || req.ContextTokens != 166667 {
		t.Fatalf("opened cause run lost its settings: %s/%s %d", req.Provider, req.Model, req.ContextTokens)
	}
	assertRequestVersion(t, req, 0)
	if err := awaitSignal(t, f.waitCtx, done); err != nil {
		t.Fatal(err)
	}
	if children := causeChildren(t, f); len(children) != 1 || children[0].Status != "succeeded" {
		t.Fatal("cause run did not finish", children)
	}
}

func caseSettingsBackgroundSnapshot(t *testing.T) {
	f := newFixture(t, nil, nil)
	entered, release := make(chan struct{}), make(chan struct{})
	selected := make(chan agent.Spec, 1)
	var slot *backgroundJob
	f.e.startBackground(f.ctx, &slot, &backgroundJob{}, func(ctx context.Context) error {
		close(entered)
		select {
		case <-release:
			selected <- f.e.agentSpec(ctx, &attemptState{stage: "brief"}, "briefer")
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	defer func() {
		slot.cancel()
		if err := waitBackground(f.waitCtx, slot); err != nil {
			t.Error(err)
		}
	}()
	awaitSignal(t, f.waitCtx, entered)
	next := f.e.settings()
	next.Roles.Briefer = Role{}
	useSettings(f, next)
	f.e.reloadSettings(f.ctx)
	close(release)
	spec := awaitSignal(t, f.waitCtx, selected)
	if spec.ProviderName != "codex" || spec.Model != "maestro" || spec.ContextTokens != 166667 {
		t.Fatal("opened background run lost its settings", spec.ProviderName, spec.Model, spec.ContextTokens)
	}
	selectedRequest := make(chan codex.Request, 1)
	f.provider.set("t1/maestro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		selectedRequest <- req
		return response(), nil
	})
	_, err := spec.Provider.Complete(f.ctx, codex.Request{Provider: spec.ProviderName, Model: spec.Model, Items: []codex.Item{{Text: "ID: t1"}}})
	if err != nil {
		t.Fatal(err)
	}
	assertRequestVersion(t, awaitSignal(t, f.waitCtx, selectedRequest), 0)
}

func caseSettingsDesignerSnapshot(t *testing.T) {
	f := newFixture(t, nil, nil)
	ctx := context.WithValue(f.ctx, modelSettingsKey{}, f.e.settings())
	next := f.e.settings()
	next.Roles.Implementer = Role{Provider: "claude", Model: "changed", ContextTokens: 500000}
	useSettings(f, next)
	f.e.reloadSettings(f.ctx)
	turn := store.DesignTurn{Kind: "compact", Model: `{"Provider":"codex","Model":"selected","context_tokens":166667}`}
	spec, err := f.e.designSpec(ctx, &attemptState{stage: "design"}, turn)
	if err != nil {
		t.Fatal(err)
	}
	selected := make(chan codex.Request, 1)
	f.provider.set("t1/selected", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		selected <- req
		return response(), nil
	})
	_, err = spec.Provider.Complete(f.ctx, codex.Request{Provider: spec.ProviderName, Model: spec.Model, Items: []codex.Item{{Text: "ID: t1"}}})
	if err != nil {
		t.Fatal(err)
	}
	req := awaitSignal(t, f.waitCtx, selected)
	if req.Provider != "codex" || req.Model != "selected" {
		t.Fatal("design turn lost its selected model", req)
	}
	assertRequestVersion(t, req, 0)
}

func caseSettingsStageSnapshot(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := f.e.newAttempt(f.task("t1"), nil)
	a.task.Attempt = 1
	a.job = &job{}
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	next := f.e.settings()
	next.Roles.Implementer = Role{Provider: "claude", Model: "changed", ContextTokens: 1000000}
	next.Roles.Reviewer = Role{}
	useSettings(f, next)
	f.e.reloadSettings(f.ctx)
	opened := f.e.agentSpec(f.ctx, a, "implementer")
	if opened.ProviderName != "codex" || opened.Model != "implementer" || opened.ContextTokens != 166667 {
		t.Fatal("settings changed between run opening and model spec", opened.ProviderName, opened.Model, opened.ContextTokens)
	}
	selected := make(chan codex.Request, 1)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		selected <- req
		return response(), nil
	})
	_, err := opened.Provider.Complete(f.ctx, codex.Request{Provider: opened.ProviderName, Model: opened.Model, Items: []codex.Item{{Text: "ID: t1"}}})
	if err != nil {
		t.Fatal(err)
	}
	assertRequestVersion(t, awaitSignal(t, f.waitCtx, selected), 0)
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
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
	bad = original
	bad.Roles.Librarian = Role{Provider: "codex", Model: "librarian"}
	useSettings(f, bad)
	f.tick()
	if !reflect.DeepEqual(original, f.e.settings()) || strings.Count(f.log.String(), "settings reload rejected") != 4 {
		t.Fatal(f.e.settings(), f.log.String())
	}
	ctx, cancel := context.WithCancel(f.ctx)
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { cancel(); return Settings{}, 0, ctx.Err() }
	if err := f.e.Tick(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if strings.Count(f.log.String(), "settings reload rejected") != 4 {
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
	waiting, unexpected := make(chan struct{}, 1), make(chan struct{}, 1)
	f.e.afterSetupWait = func() { waiting <- struct{}{} }
	f.provider.set("t1/", func(context.Context, codex.Request, int) (codex.Response, error) {
		unexpected <- struct{}{}
		return codex.Response{}, errors.New("unset model reached provider")
	})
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
	close(release)
	select {
	case <-waiting:
	case <-unexpected:
		t.Fatal("successor review reached the provider while required roles were unset")
	case <-f.waitCtx.Done():
		t.Fatal("completed implement did not reach setup wait", f.log.String())
	}
	runs := f.runs("t1")
	if len(runsAt(runs, "review")) != 0 || runsAt(runs, "implement")[0].Status != "succeeded" || runsAt(runs, "gate")[0].Status != "succeeded" {
		t.Fatal("open run did not finish without opening its successor", runs)
	}
	ready.Roles.Reviewer.Model = "review-after-setup"
	for _, task := range []string{"t1", "t2", "goal-review"} {
		f.provider.set(task+"/review-after-setup", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	}
	useSettings(f, ready)
	f.done()
	review := runsAt(f.runs("t1"), "review")
	if len(review) != 1 || !reflect.DeepEqual(modelsForRun(t, f, review[0].ID), []string{"review-after-setup"}) {
		t.Fatal("waiting review did not use configured settings", review)
	}
}

func useSettings(f *fixture, s Settings) {
	version := f.e.settingsVersion + 1
	f.e.deps.Reload = func(context.Context) (Settings, uint64, error) { return s, version, nil }
}
