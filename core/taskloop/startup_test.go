package taskloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestWorkspaceParentUnavailable(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	parent := filepath.Join(o.Home, "theora-work")
	put(t, parent, "occupied")
	res, err := run(t.Context(), g.ID, o)
	if err == nil || !strings.Contains(err.Error(), parent) || res.Dir != "" || len(p.requests) != 0 || get(t, o.Home, "theora-work") != "occupied" {
		t.Fatalf("workspace setup: %+v, %v", res, err)
	}
}

// The workspace and home are prepared before the first worker starts.
func TestWorkerStartFailure(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	failure := errors.New("worker fixture unavailable")
	o.StartWorker = func(context.Context, string, string, sandbox.Policy, sandbox.Env) (taskloop.Worker, error) {
		return nil, failure
	}
	observer := &script{turns: []codex.Response{reply(spawn("check startup"), call("wait"))}}
	o.Orchestrator = observer
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("unexpected success")
	}
	checkPrivateHome(t, o.Home)
	var piece struct{ Report struct{ Detail string } }
	if err := json.Unmarshal([]byte(output(observer.requests[len(observer.requests)-1], "wait")), &piece); err != nil || !strings.Contains(piece.Report.Detail, failure.Error()) {
		t.Fatalf("wait report: %+v, %v", piece, err)
	}
}
