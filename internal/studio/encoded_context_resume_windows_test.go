package studio

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestEncodedContextProtectedResume(t *testing.T) {
	ctx := context.Background()
	s, c, _ := productionRouteFixture(t, strings.Repeat("<&", 2000))
	r := c.Request
	r.Instructions = nil
	r.Content = r.Content[len(r.Content)-1:]
	cmd := InvocationContextCommand{Lane: c.Lane, Run: c.Run, Previous: c.ContextView, Checkpoint: "checkpoint", RemainingWork: "work", Request: r}
	cmd.Request.Content[0].Text = strings.Repeat("<&", 1000)
	v, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if v.State != "ready" || v.Observation.EnvelopeBytes == 0 || len(v.Invocation.Instructions) == 0 {
		t.Fatalf("missing protected admission: %+v", v)
	}
	cmd.Previous = v.ID
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrContextUnchanged) {
		t.Fatalf("unchanged: %v", err)
	}
	cmd.Request.Content[0].Text = "short"
	next, err := s.ComposeInvocationContext(ctx, cmd)
	if err != nil || next.Observation.EnvelopeBytes >= v.Observation.EnvelopeBytes {
		t.Fatalf("resume: %v", err)
	}
	cmd.Previous = next.ID
	cmd.Request.Scope.Principal = "foreign"
	if _, err = s.ComposeInvocationContext(ctx, cmd); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign: %v", err)
	}
}
