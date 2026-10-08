package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestEngineTransientProviderErrorsDoNotPauseAuth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		resp  codex.Response
		err   error
		pause bool
	}{
		{"model unsupported", codex.Response{}, &codex.ErrModelUnsupported{Status: 400, Body: "The 'm' model is not supported"}, false},
		{"overloaded", codex.Response{}, fmt.Errorf("server_is_overloaded: busy: %w", codex.ErrProviderUnavailable), false},
		{"other failed", codex.Response{Status: "failed", ErrorCode: "invalid_model", Error: "bad model"}, nil, true},
		{"rejected", codex.Response{}, &codex.ErrProviderRejected{Status: 400, Body: "denied"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkProviderAdmission(t, tc.resp, tc.err, tc.pause)
		})
	}
}

func checkProviderAdmission(t *testing.T, resp codex.Response, cause error, pause bool) {
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, f.dir, "codex", stamp)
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
	setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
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
