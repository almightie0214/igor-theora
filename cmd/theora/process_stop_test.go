package main_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os/exec"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 96: stopping a running Task through the console leaves that run canceled.
func TestSRTProcessConsoleStop(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	id := registerTask(t, home, profile, projectRepo(t), "Publish the note", "The note is ready")
	configureModel(t, home, profile)
	started := make(chan struct{}, 1)
	model := testdir.ModelServer(t, func(r *http.Request, _ codex.Request) (codex.Response, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
		return codex.Response{}, r.Context().Err()
	})
	c := startConsole(t, home, profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := "/api/tasks/" + id
	cmd := childCLI(t, home, profile, model, "run", id)
	var output bytes.Buffer
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	wait := sync.OnceValue(cmd.Wait)
	t.Cleanup(func() {
		if err := wait(); err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				t.Error(err)
			}
		}
		if t.Failed() {
			t.Log(output.String())
		}
	})
	receive(t, started, events, "running Task's provider request")
	c.call("POST", path+"/stop", nil, 200)
	waitConsole(t, events, "Task to stop", func() bool {
		var detail store.ConsoleDetail
		c.get(path, &detail)
		if detail.Summary.Status != "stopped" {
			return false
		}
		if detail.Summary.Reason != "canceled" {
			t.Fatalf("stop reason: %s", detail.Summary.Reason)
		}
		return true
	})
	wait()
}
