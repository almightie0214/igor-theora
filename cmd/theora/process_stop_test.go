package main_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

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
	for range 2 {
		attach := watchRun(t, c.pid)
		c.call("POST", path+"/run", nil, 200)
		receive(t, started, events, "running Task's provider request")
		exited := attach()
		if exited == nil {
			t.Fatal("no running harness")
		}
		c.call("POST", path+"/run", nil, 409)
		var detail store.ConsoleDetail
		c.get(path, &detail)
		if detail.Summary.Display != "running" {
			t.Fatalf("live task: %+v", detail.Summary)
		}
		c.call("POST", path+"/stop", nil, 200)
		waitCtx, stopWait := context.WithTimeout(ctx, 30*time.Second)
		waitTaskStatus(t, waitCtx, events, id, "canceled")
		stopWait()
		c.get(path, &detail)
		if detail.Summary.Display != "stopped" || detail.Summary.Reason != "canceled" {
			t.Fatalf("stopped task: %+v", detail.Summary)
		}
		waitEvent(t, exited, events, "stopped harness to exit")
		var stop struct {
			Kind, Actor    string
			ProviderDetail string `json:"provider_detail"`
		}
		if len(detail.Decisions) == 0 {
			t.Fatal("no stop record")
		}
		if err := json.Unmarshal(detail.Decisions[len(detail.Decisions)-1], &stop); err != nil {
			t.Fatal(err)
		}
		if stop.Kind != "stop" || stop.Actor != "harness" || stop.ProviderDetail != "" {
			t.Fatalf("user stop recorded as provider failure: %+v", stop)
		}
	}
}

func TestConsoleRunStartupFailure(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	away := j.repo + "-moved"
	if err := os.Rename(j.repo, away); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(away, j.repo); err != nil {
			t.Error(err)
		}
	}()
	c := startConsole(t, j.home, j.profile, "")
	path := "/api/tasks/" + j.id
	why := c.call("POST", path+"/run", nil, 409)
	var detail store.ConsoleDetail
	c.get(path, &detail)
	var body struct{ Error string }
	if err := json.Unmarshal(why, &body); err != nil {
		t.Fatal(err)
	}
	if detail.Summary.Display != "stopped" || detail.Summary.Stop == nil || body.Error == "" || body.Error != *detail.Summary.Stop {
		t.Fatalf("start failure: %s, %+v", why, detail.Summary)
	}
}
