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
