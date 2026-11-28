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
	"strings"
	"testing"
	"testing/synctest"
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
		{"usage limit", codex.Response{Status: "failed", ErrorCode: "usage_limit_reached", Error: "usage limit"}, nil, false, false},
		{"rate limit", codex.Response{Status: "failed", ErrorCode: "rate_limit_exceeded", Error: "rate limit"}, nil, false, false},
		{"credit", codex.Response{Status: "failed", ErrorCode: "credit_balance_exhausted", Error: "no credits"}, nil, false, false},
		{"insufficient quota credit", codex.Response{Status: "failed", ErrorCode: "insufficient_quota", Error: "no credits"}, nil, false, false},
		{"organization spend", codex.Response{Status: "failed", ErrorCode: "organization_spend_limit_exceeded", Error: "no credits"}, nil, false, false},
		{"project spend", codex.Response{Status: "failed", ErrorCode: "project_spend_limit_exceeded", Error: "no credits"}, nil, false, false},
		{"organization usage", codex.Response{Status: "failed", ErrorCode: "organization_usage_limit_exceeded", Error: "no credits"}, nil, false, false},
		{"coral credit", codex.Response{Status: "failed", ErrorCode: "insufficient_credits", Error: "no credits"}, nil, false, false},
		{"claude spend", codex.Response{Status: "failed", ErrorCode: "enforced_spend_limit_reached", Error: "no credits"}, nil, false, false},
		{"http quota", codex.Response{}, &codex.ErrQuotaReached{Body: "usage limit"}, false, false},
		{"http credit", codex.Response{}, &codex.ErrCreditExhausted{Status: 429, Body: "no credits"}, false, false},
		{"usage not included", codex.Response{Status: "failed", ErrorCode: "usage_not_included", Error: "subscription"}, nil, true, false},
		{"rejected", codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "denied"}, true, false},
		{"refresh unavailable", codex.Response{}, codex.ErrProviderUnavailable, false, true},
		{"refresh rejected", codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "denied"}, false, true},
		{"refresh failed", codex.Response{Status: "failed", Error: "refusal"}, nil, false, true},
		{"refresh completed", codex.Response{Status: "completed"}, nil, true, true},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) {

			if tc.refresh {
				checkRefreshAdmission(t, tc.resp, tc.err, tc.pause)
				return
			}
			checkProviderAdmission(t, tc.resp, tc.err, tc.pause)
		}))
	}
	for _, tc := range []struct {
		name    string
		resp    codex.Response
		err     error
		failure graph.Failure
	}{
		{"request", codex.Response{}, &codex.ErrRequestRejected{Status: 400, Body: "invalid arguments"}, graph.InternalError},
		{"other failed", codex.Response{Status: "failed", ErrorCode: "invalid_model", Error: "bad model"}, nil, graph.InternalError},
		{"missing code", codex.Response{Status: "failed", Error: "refusal"}, nil, graph.InternalError},
		{"incomplete", codex.Response{Status: "incomplete"}, nil, graph.InternalError},
		{"unknown status", codex.Response{Status: "unexpected"}, nil, graph.InternalError},
		{"context", codex.Response{Status: "failed", ErrorCode: "context_length_exceeded", Error: "too long"}, nil, graph.ContextOverflow},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) { checkTerminalProviderFailure(t, tc.resp, tc.err, tc.failure) }))
	}
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"empty roles at startup", caseAdmissionEmptyRoles},
		{"implementer unavailable at startup", func(t *testing.T) { caseAdmissionRequiredRole(t, "implementer", false) }},
		{"implementer unavailable after reload", func(t *testing.T) { caseAdmissionRequiredRole(t, "implementer", true) }},
		{"reviewer unavailable at startup", func(t *testing.T) { caseAdmissionRequiredRole(t, "reviewer", false) }},
		{"reviewer unavailable after reload", func(t *testing.T) { caseAdmissionRequiredRole(t, "reviewer", true) }},
	} {
		t.Run(tc.name, tc.run)
	}
}

func caseAdmissionEmptyRoles(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseAdmissionEmptyRoles)
}

func bubblecaseAdmissionEmptyRoles(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	ready := f.e.settings()
	f.deps.Roles = Roles{}
	f.e = New(f.deps)
	f.tick()
	assertSetupAdmission(t, f, []string{"implementer", "reviewer"})
	useSettings(f, ready)
	f.done()
	if len(readState(t, f).SetupNeeded) != 0 {
		t.Fatal("setup observation survived valid roles")
	}
}

func caseAdmissionRequiredRole(t *testing.T, role string, reload bool) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { checkAdmissionRequiredRole(t, role, reload) })
}

func checkAdmissionRequiredRole(t *testing.T, role string, reload bool) {

	f := newFixture(t, oneTask(), nil)
	ready := f.e.settings()
	missing := ready
	if role == "implementer" {
		missing.Roles.Implementer = Role{}
	} else {
		missing.Roles.Reviewer = Role{}
	}
	if reload {
		useSettings(f, missing)
	} else {
		f.deps.Roles = missing.Roles
		f.e = New(f.deps)
	}
	f.tick()
	assertSetupAdmission(t, f, []string{role})
	useSettings(f, ready)
	f.done()
	if len(readState(t, f).SetupNeeded) != 0 {
		t.Fatal("login settings did not clear setup")
	}
}

func assertSetupAdmission(t *testing.T, f *fixture, needed []string) {
	if f.provider.requestCount() != 0 || len(f.runs("T-1")) != 0 || !reflect.DeepEqual(readState(t, f).SetupNeeded, needed) {
		t.Fatalf("unset roles admitted work: runs=%+v state=%+v", f.runs("T-1"), readState(t, f))
	}
	writes := 0
	f.e.deps.StateChanged = func() { writes++ }
	if f.e.canStart() || f.e.canStart() || writes != 0 {
		t.Fatal("unchanged setup admitted work or rewrote state", writes)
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
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if req.Refresh {
			return resp, cause
		}
		return writeSubmit("t1.txt", "complete\n"), nil
	})
	req := codex.Request{Refresh: true, Provider: "claude", Model: "implementer", Items: []codex.Item{{Kind: "message", Role: "user", Text: "ID: T-1"}}}
	got, err := (observedProvider{engine: f.e, task: "G-1/T-1", stage: "implement"}).Complete(f.ctx, req)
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
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return resp, cause
		}
		return writeSubmit("t1.txt", "continued\n"), nil
	})
	f.until(func() bool {
		return f.provider.count("T-1/implementer") == 1 && f.task("T-1").Status == graph.ReadyStatus
	})
	assertProviderFailure(t, f, pause)
	assertAuthObservation(t, f, pause)
	if pause {
		assertAuthStaysPaused(t, f, stamp)
		return
	}
	assertBackoffThenContinues(t, f)
}

func checkTerminalProviderFailure(t *testing.T, resp codex.Response, cause error, want graph.Failure) {
	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return resp, cause
	})
	f.until(func() bool { return len(runsAt(f.runs("T-1"), "implement")) > 0 })
	f.waitJobs()
	runs := runsAt(f.runs("T-1"), "implement")
	if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Failure != want {
		t.Fatalf("terminal provider failure = %+v, want %s", runs, want)
	}
	diagnostic := resp.Error
	if cause != nil {
		diagnostic = cause.Error()
	}
	if want == graph.InternalError && diagnostic != "" && !strings.Contains(runs[0].Result, diagnostic) {
		t.Fatal("provider error missing from run result", runs[0].Result)
	}
	if !f.e.canStart() || f.e.backoff != 0 || !f.e.startAfter.IsZero() {
		t.Fatal("request or context failure blocked admission", f.e.authPaused, f.e.backoff, f.e.startAfter)
	}
	assertAuthObservation(t, f, false)
}

func assertProviderFailure(t *testing.T, f *fixture, pause bool) {
	want := graph.ProviderUnavailable
	if pause {
		want = graph.ProviderRejected
	}
	for _, run := range f.runs("T-1") {
		if run.Stage == "implement" && run.Failure == want {
			return
		}
	}
	t.Fatalf("implement failure missing %s in %+v", want, f.runs("T-1"))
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
	if f.provider.count("T-1/implementer") != 1 || f.e.canStart() {
		t.Fatal("auth pause did not hold")
	}
	setAuthFileTime(t, "codex", stamp.Add(time.Hour))
	f.done()
	if f.task("T-1").Attempt != 1 || f.provider.count("T-1/implementer") != 2 {
		t.Fatal("auth file change did not continue the attempt")
	}
}

func assertBackoffThenContinues(t *testing.T, f *fixture) {
	f.clock.advance(time.Minute - time.Second)
	f.tick()
	if f.provider.count("T-1/implementer") != 1 {
		t.Fatal("backoff ended early")
	}
	f.clock.advance(time.Second)
	f.done()
	if f.task("T-1").Attempt != 1 || f.e.authPaused || readState(t, f).AuthPaused != nil {
		t.Fatal("backoff did not continue without auth pause")
	}
}
