package main

import (
	"context"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

func (c *parentClock) Now() time.Time { return c.at }

func (c *parentClock) Wait(ctx context.Context, d time.Duration) error {
	c.waits = append(c.waits, d)
	c.at = c.at.Add(d)
	return ctx.Err()
}

func caseParentFailureWindowAndTaskSelection(t *testing.T) {
	t.Parallel()
	f := parentFailures{}
	now := time.Now()
	f.add(now, 1)
	f.add(now.Add(11*time.Minute), 2)
	f.add(now.Add(12*time.Minute), 1)
	if !reflect.DeepEqual(f.exits, []int{2, 1}) {
		t.Fatalf("window: %+v", f)
	}
	_, s := projectStore(t)
	ref := seedTask(t, s)
	first := seedRun(t, s, "implement", 1)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"other","title":"other","spec":"spec","tasks":[{"id":"new","title":"new","spec":"spec","touches":["new.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	second, err := s.StartRun(ctx, store.Run{GoalID: "other", TaskID: "new", Stage: "implement", Attempt: 1, Round: 1, StartedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	other := graph.TaskRef{GoalID: "other", ID: "new"}
	got, err := parentTask(ctx, s)
	if err != nil || !reflect.DeepEqual(got, other) {
		t.Fatalf("newest open: %+v %v", got, err)
	}
	if err := s.FinishRun(ctx, second, "failed", graph.InternalError, `{}`, store.Usage{}, now); err != nil {
		t.Fatal(err)
	}
	got, err = parentTask(ctx, s)
	if err != nil || !reflect.DeepEqual(got, ref) {
		t.Fatalf("open preferred: %+v %v", got, err)
	}
	if err := s.FinishRun(ctx, first, "failed", graph.InternalError, `{}`, store.Usage{}, now); err != nil {
		t.Fatal(err)
	}
	got, err = parentTask(ctx, s)
	if err != nil || !reflect.DeepEqual(got, other) {
		t.Fatalf("latest fallback: %+v %v", got, err)
	}
}

func parentTestOptions(binary string, out, stderr io.Writer) parentOptions {
	return parentOptions{support: func(context.Context, string) (executionSupport, error) {
		return executionSupport{Parent: 1, Child: 1}, nil
	}, ui: &parentUIOptions{address: "http://127.0.0.1:0", start: func(string, string, string, string) (int, func() error, error) {
		return 0, func() error { return nil }, nil
	}}, binary: binary, stdin: strings.NewReader("console input"), stdout: out, stderr: stderr,
		clock: &parentClock{at: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}, once: engine.MaestroOnce,
		logger: slog.New(slog.NewTextHandler(stderr, nil))}
}

type parentClock struct {
	clock
	at    time.Time
	waits []time.Duration
}
