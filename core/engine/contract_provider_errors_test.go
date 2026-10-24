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
