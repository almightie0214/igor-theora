package main_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
)

type pendingRequest struct {
	started chan struct{}
	other   http.RoundTripper
}

func (p pendingRequest) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "POST" {
		return p.other.RoundTrip(r)
	}
	close(p.started)
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestConsoleStopsRun(t *testing.T) {
	fixture := newTaskCLI(t)
	fixture.command("task", "add", fixture.path)
	fixture.fakeProvider("")
	c := startHomeConsole(t, fixture.home)
	pending := pendingRequest{started: make(chan struct{}), other: fixture.client.Transport}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- cli.Command(ctx, []string{"run", "demo"}, &http.Client{Transport: pending}, io.Discard)
	}()
	select {
	case <-pending.started:
	case err := <-done:
		t.Fatalf("run ended before request: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	c.check("POST", "/api/tasks/demo/stop", "", "", nil, 200)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	fixture.count(1, "SELECT count(*) FROM tasks WHERE end_reason='canceled'")
	fixture.count(1, "SELECT count(*) FROM decisions WHERE kind='stop' AND choice='canceled' AND reason<>''")
	c.check("POST", "/api/tasks/demo/stop", "", "", nil, 409)
}
