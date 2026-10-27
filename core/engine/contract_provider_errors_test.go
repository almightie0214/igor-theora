package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestProviderAdmission(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, tc := range []struct {
		name    string
		resp    codex.Response
		err     error
		pause   bool
		refresh bool
	}{
		{"model unsupported", codex.Response{}, &codex.ErrModelUnsupported{Status: 400, Body: "The 'm' model is not supported"}, false, false},
		{"overloaded", codex.Response{}, fmt.Errorf("server_is_overloaded: busy: %w", codex.ErrProviderUnavailable), false, false},
		{"other failed", codex.Response{Status: "failed", ErrorCode: "invalid_model", Error: "bad model"}, nil, true, false},
		{"rejected", codex.Response{}, &codex.ErrProviderRejected{Status: 400, Body: "denied"}, true, false},
		{"refresh unavailable", codex.Response{}, codex.ErrProviderUnavailable, false, true},
		{"refresh rejected", codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "denied"}, false, true},
		{"refresh failed", codex.Response{Status: "failed", Error: "refusal"}, nil, false, true},
		{"refresh completed", codex.Response{Status: "completed"}, nil, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {

			if tc.refresh {
				checkRefreshAdmission(t, tc.resp, tc.err, tc.pause)
				return
			}
			checkProviderAdmission(t, tc.resp, tc.err, tc.pause)
		})
	}
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"empty roles at startup", caseAdmissionEmptyRoles},
		{"briefer unavailable at startup", func(t *testing.T) { caseAdmissionBriefer(t, false) }},
		{"briefer unavailable after reload", func(t *testing.T) { caseAdmissionBriefer(t, true) }},
		{"settings release auth pause", caseAdmissionAuthSettings},
		{"late settings rejection", func(t *testing.T) { caseAdmissionLate(t, true, false) }},
		{"late settings failed", func(t *testing.T) { caseAdmissionLate(t, true, true) }},
		{"late credentials rejection", func(t *testing.T) { caseAdmissionLate(t, false, false) }},
		{"late credentials failed", func(t *testing.T) { caseAdmissionLate(t, false, true) }},
		{"late incomplete rejection", func(t *testing.T) { caseAdmissionAgentLate(t, "incomplete") }},
		{"late unknown rejection", func(t *testing.T) { caseAdmissionAgentLate(t, "unknown") }},
		{"sent credentials decide pause", caseAdmissionSentCredentials},
		{"late rejection leaves newer pause", caseAdmissionConcurrent},
		{"unrelated or unreadable credentials", caseAdmissionFiles},
	} {
		t.Run(tc.name, tc.run)
	}
}

func caseAdmissionEmptyRoles(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	ready := f.e.settings()
	f.deps.Roles = Roles{}
	f.e = New(f.deps)
	f.tick()
	assertSetupAdmission(t, f, []string{"implementer", "reviewer", "maestro", "briefer"})
	useSettings(f, ready)
	f.done()
	if len(readState(t, f).SetupNeeded) != 0 {
		t.Fatal("setup observation survived valid roles")
	}
}

func caseAdmissionBriefer(t *testing.T, reload bool) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	ready := f.e.settings()
	missing := ready
	missing.Roles.Briefer = Role{}
	if reload {
		useSettings(f, missing)
	} else {
		f.deps.Roles = missing.Roles
		f.e = New(f.deps)
	}
	f.tick()
	assertSetupAdmission(t, f, []string{"briefer"})
	useSettings(f, ready)
	f.done()
	if len(readState(t, f).SetupNeeded) != 0 {
		t.Fatal("login settings did not clear setup")
	}
}

func assertSetupAdmission(t *testing.T, f *fixture, needed []string) {
	if f.provider.requestCount() != 0 || len(f.runs("t1")) != 0 || !reflect.DeepEqual(readState(t, f).SetupNeeded, needed) {
		t.Fatalf("unset roles admitted work: runs=%+v state=%+v", f.runs("t1"), readState(t, f))
	}
	writes := 0
	f.e.deps.StateChanged = func() { writes++ }
	if f.e.canStart() || f.e.canStart() || writes != 0 {
		t.Fatal("unchanged setup admitted work or rewrote state", writes)
	}
}

func caseAdmissionAuthSettings(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "denied"}
			})
			f.until(func() bool { return f.e.authPaused && len(f.e.active) == 0 })
			f.tick()
			if f.provider.count("t1/implementer") != 1 {
				t.Fatal("unchanged auth retried")
			}
			next := f.e.settings()
			next.Roles.Implementer.Provider = provider
			useSettings(f, next)
			if provider == "claude" {
				f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
					return writeSubmit("t1.txt", "new provider\n"), nil
				})
				f.done()
				if readState(t, f).AuthPaused != nil {
					t.Fatal("settings did not clear auth observation")
				}
				return
			}
			f.until(func() bool { return f.provider.count("t1/implementer") == 2 && len(f.e.active) == 0 })
			if !f.e.authPaused || f.e.canStart() || readState(t, f).AuthPaused == nil {
				t.Fatal("same provider rejection did not pause the new version")
			}
		})
	}
}

func caseAdmissionLate(t *testing.T, settingsChange, failed bool) {
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	setAuthFileTime(t, "claude", stamp)
	setNamedAuthTime(t, "codex-auth-2.json", stamp.Add(100*time.Hour))
	entered, next := make(chan codex.Request, 1), make(chan codex.Request, 1)
	release := make(chan struct{})
	old := func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			next <- req
			return admissionRejection("codex-auth.json", stamp.Add(time.Hour), failed)
		}
		entered <- req
		select {
		case <-release:
			return admissionRejection("codex-auth.json", stamp, failed)
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	}
	f.provider.set("t1/implementer", old)
	f.provider.set("t1/new-model", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		next <- req
		return admissionRejection("claude-auth.json", stamp, failed)
	})
	f.tick()
	first := awaitSignal(t, f.waitCtx, entered)
	assertRequestVersion(t, first, 0)
	f.tick()
	bad := f.e.settings()
	bad.Limits.MaxRunDuration = 0
	useSettings(f, bad)
	f.tick()
	if f.provider.count("t1/implementer") != 1 || f.e.settings().version != 0 {
		t.Fatal("unchanged wake or invalid settings changed the open request")
	}
	if settingsChange {
		good := f.e.settings()
		good.Roles.Implementer.Provider, good.Roles.Implementer.Model = "claude", "new-model"
		useSettings(f, good)
		f.tick()
	} else {
		setAuthFileTime(t, "codex", stamp.Add(time.Hour))
		f.tick()
	}
	close(release)
	f.waitJobs()
	if f.e.authPaused || !f.e.canStart() {
		t.Fatal("late rejection or its cleanup stopped the new request")
	}
	f.tick()
	second := awaitSignal(t, f.waitCtx, next)
	want := uint64(0)
	if settingsChange {
		want = 1
	}
	assertRequestVersion(t, second, want)
	f.waitJobs()
	f.tick()
	if !f.e.authPaused || f.e.canStart() || readState(t, f).AuthPaused == nil {
		t.Fatal("new request rejection did not stop admission")
	}
	bad = f.e.settings()
	bad.Limits.MaxRunDuration = 0
	useSettings(f, bad)
	f.tick()
	f.tick()
	if f.provider.requestCount() != 2 {
		t.Fatal("same version or invalid settings retried a rejection", f.provider.requestCount())
	}
}

func caseAdmissionAgentLate(t *testing.T, status string) {
	f := newFixture(t, oneTask(), nil)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if status == "incomplete" && n == 0 {
			return codex.Response{Status: status}, nil
		}
		entered <- struct{}{}
		select {
		case <-release:
			return codex.Response{Status: status}, nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.provider.set("t1/new-model", func(context.Context, codex.Request, int) (codex.Response, error) {
		return codex.Response{Status: status}, nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	next := f.e.settings()
	next.Roles.Implementer.Model = "new-model"
	useSettings(f, next)
	f.tick()
	close(release)
	f.waitJobs()
	if f.e.authPaused || !f.e.canStart() {
		t.Fatal("old agent rejection stopped the new settings")
	}
	f.until(func() bool { return f.e.authPaused && len(f.e.active) == 0 })
	want := 1
	if status == "incomplete" {
		want = 2
	}
	if f.provider.count("t1/new-model") != want || f.e.canStart() {
		t.Fatal("new settings did not stop after their own rejection")
	}
	f.tick()
	if f.provider.count("t1/new-model") != want {
		t.Fatal("unchanged settings retried an agent rejection")
	}
}

func admissionRejection(file string, stamp time.Time, failed bool) (codex.Response, error) {
	result := codex.Response{AuthUses: []codex.AuthUse{{File: file, Stamp: stamp}}}
	if failed {
		result.Status, result.Error = "failed", "refused"
		return result, nil
	}
	return result, &codex.ErrProviderRejected{Status: 400, Body: "refused"}
}

func assertRequestVersion(t *testing.T, req codex.Request, want uint64) {
	if req.SettingsVersion == nil || *req.SettingsVersion != want {
		t.Fatalf("request settings version %v, want %d", req.SettingsVersion, want)
	}
}

func setNamedAuthTime(t *testing.T, name string, stamp time.Time) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".theora", "config", name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func caseAdmissionSentCredentials(t *testing.T) {
	f := newFixture(t, nil, nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	entered, release, done := make(chan struct{}, 1), make(chan struct{}), make(chan error, 1)
	f.provider.set("t1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return admissionRejection("codex-auth.json", stamp.Add(time.Hour), false)
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	go func() {
		_, err := (observedProvider{engine: f.e, run: 1, stage: "implement"}).Complete(f.ctx, codex.Request{Provider: "codex", Model: "implementer", Items: []codex.Item{{Text: "ID: t1"}}})
		done <- err
	}()
	awaitSignal(t, f.waitCtx, entered)
	setAuthFileTime(t, "codex", stamp.Add(time.Hour))
	close(release)
	if err := awaitSignal(t, f.waitCtx, done); err == nil || !f.e.authPaused || f.e.canStart() {
		t.Fatal("rejected sent credentials did not pause", err)
	}
}

func caseAdmissionConcurrent(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	f.e.deps.Limits.MaxParallelTasks = 1
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	setAuthFileTime(t, "claude", stamp)
	entered, second := make(chan codex.Request, 1), make(chan codex.Request, 1)
	release := make(chan struct{})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		entered <- req
		select {
		case <-release:
			return admissionRejection("codex-auth.json", stamp, false)
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.provider.set("t2/new-model", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		second <- req
		return admissionRejection("claude-auth.json", stamp, false)
	})
	f.tick()
	assertRequestVersion(t, awaitSignal(t, f.waitCtx, entered), 0)
	s := f.e.settings()
	s.Roles.Implementer.Provider, s.Roles.Implementer.Model, s.Limits.MaxParallelTasks = "claude", "new-model", 2
	useSettings(f, s)
	f.tick()
	assertRequestVersion(t, awaitSignal(t, f.waitCtx, second), 1)
	f.until(func() bool { return len(f.e.active) == 1 && f.e.authPaused })
	close(release)
	f.waitJobs()
	f.tick()
	if !f.e.authPaused || f.e.canStart() || f.e.authVersion != 1 || f.provider.requestCount() != 2 {
		t.Fatal("old result overwrote or bypassed the newer rejection")
	}
}

func caseAdmissionFiles(t *testing.T) {
	f := newFixture(t, nil, nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	setAuthFileTime(t, "claude", stamp)
	setNamedAuthTime(t, "codex-auth-2.json", stamp.Add(100*time.Hour))
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return admissionRejection("codex-auth.json", stamp, false)
	})
	provider := observedProvider{engine: f.e, run: 1, stage: "implement"}
	req := codex.Request{Provider: "codex", Model: "implementer", Fallback: []codex.Target{{Provider: "claude"}}, Items: []codex.Item{{Text: "ID: t1"}}}
	_, _ = provider.Complete(f.ctx, req)
	setAuthFileTime(t, "xai", stamp.Add(time.Hour))
	setNamedAuthTime(t, "codex-auth-01.json", stamp.Add(time.Hour))
	setNamedAuthTime(t, "codex-auth-3.json.tmp", stamp.Add(time.Hour))
	if f.e.canStart() {
		t.Fatal("unrelated files cleared admission")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".theora", "config")
	hold := dir + "-held"
	if err := os.Rename(dir, hold); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if f.e.canStart() {
		t.Error("unreadable credentials cleared admission")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(hold, dir); err != nil {
		t.Fatal(err)
	}
	if f.e.canStart() {
		t.Fatal("restoring unchanged credentials cleared admission")
	}
	setAuthFileTime(t, "claude", stamp.Add(time.Hour))
	if !f.e.canStart() {
		t.Fatal("changed fallback provider did not clear admission")
	}
	_, _ = provider.Complete(f.ctx, req)
	if f.e.canStart() {
		t.Fatal("current credentials were rejected but did not pause")
	}
	setAuthFileTime(t, "codex", stamp.Add(time.Hour))
	if !f.e.canStart() {
		t.Fatal("changed account hidden by a later timestamp on another account")
	}
}

func checkRefreshAdmission(t *testing.T, resp codex.Response, cause error, paused bool) {
	f := newFixture(t, oneTask(), nil)
	f.e.authPaused = paused
	if paused {
		f.e.backoff = time.Minute
		f.e.startAfter = f.clock.Now().Add(time.Minute)
	}
	backoff, startAfter := f.e.backoff, f.e.startAfter
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if req.Refresh {
			return resp, cause
		}
		return writeSubmit("t1.txt", "complete\n"), nil
	})
	req := codex.Request{Refresh: true, Provider: "claude", Model: "implementer", Items: []codex.Item{{Kind: "message", Role: "user", Text: "ID: t1"}}}
	got, err := (observedProvider{engine: f.e, task: "g1/t1", stage: "implement"}).Complete(f.ctx, req)
	if !reflect.DeepEqual(got, resp) || err != cause {
		t.Fatalf("refresh changed provider result: %+v %v", got, err)
	}
	if f.e.backoff != backoff || f.e.startAfter != startAfter || f.e.authPaused != paused || len(f.e.authNotified) != 0 {
		t.Fatalf("refresh changed admission: backoff=%s after=%s auth=%v", f.e.backoff, f.e.startAfter, f.e.authPaused)
	}
	if !paused {
		f.done()
	}
}

func checkProviderAdmission(t *testing.T, resp codex.Response, cause error, pause bool) {
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return resp, cause
		}
		return writeSubmit("t1.txt", "continued\n"), nil
	})
	f.until(func() bool {
		return f.provider.count("t1/implementer") == 1 && f.task("t1").Status == graph.ReadyStatus
	})
	assertProviderFailure(t, f, pause)
	assertAuthObservation(t, f, pause)
	if pause {
		assertAuthStaysPaused(t, f, stamp)
		return
	}
	assertBackoffThenContinues(t, f)
}

func assertProviderFailure(t *testing.T, f *fixture, pause bool) {
	want := graph.ProviderUnavailable
	if pause {
		want = graph.ProviderRejected
	}
	for _, run := range f.runs("t1") {
		if run.Stage == "implement" && run.Failure == want {
			return
		}
	}
	t.Fatalf("implement failure missing %s in %+v", want, f.runs("t1"))
}

func assertAuthObservation(t *testing.T, f *fixture, pause bool) {
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state"))
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(data, &value) != nil {
		t.Fatalf("state: %s", data)
	}
	raw := string(value["auth_paused"])
	if pause {
		if raw == "null" || raw == "" || f.e.canStart() {
			t.Fatalf("auth pause missing: %s", data)
		}
		return
	}
	if raw != "null" || f.e.authPaused {
		t.Fatalf("transient error paused auth: %s paused=%v", data, f.e.authPaused)
	}
}

func assertAuthStaysPaused(t *testing.T, f *fixture, stamp time.Time) {
	f.clock.advance(time.Hour)
	f.tick()
	if f.provider.count("t1/implementer") != 1 || f.e.canStart() {
		t.Fatal("auth pause did not hold")
	}
	setAuthFileTime(t, "codex", stamp.Add(time.Hour))
	f.done()
	if f.task("t1").Attempt != 1 || f.provider.count("t1/implementer") != 2 {
		t.Fatal("auth file change did not continue the attempt")
	}
}

func assertBackoffThenContinues(t *testing.T, f *fixture) {
	f.clock.advance(time.Minute - time.Second)
	f.tick()
	if f.provider.count("t1/implementer") != 1 {
		t.Fatal("backoff ended early")
	}
	f.clock.advance(time.Second)
	f.done()
	if f.task("t1").Attempt != 1 || f.e.authPaused || readState(t, f).AuthPaused != nil {
		t.Fatal("backoff did not continue without auth pause")
	}
}
