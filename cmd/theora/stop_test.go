package main_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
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
	t.Parallel()
	fixture := newTaskCLI(t)
	id := fixture.add()
	fixture.fakeProvider("planner")
	c := startHomeConsole(t, fixture.home, fixture.profile)
	pending := pendingRequest{started: make(chan struct{}), other: fixture.client.Transport}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- cli.Command(ctx, []string{"run", id}, fixture.home, fixture.profile, &http.Client{Transport: pending}, io.Discard)
	}()
	select {
	case <-pending.started:
	case err := <-done:
		t.Fatalf("run ended before request: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	c.check("POST", "/api/tasks/"+id+"/stop", "", "", nil, 200)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	c.check("POST", "/api/tasks/"+id+"/stop", "", "", nil, 409)
	out := fixture.command("status", id)
	for _, want := range []string{id + "  끝남: canceled", "harness  Task 끝남 → canceled", "종료 canceled"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
}
