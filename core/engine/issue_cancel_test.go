package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

type issueNoteClock struct {
	Clock
	request   context.Context
	mu        sync.Mutex
	noteCtx   context.Context
	parentErr error
	duration  time.Duration
}

func (c *issueNoteClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	child, cancel := c.Clock.WithTimeout(ctx, d)
	if c.request.Err() != nil && d == 30*time.Second {
		c.mu.Lock()
		if c.noteCtx == nil {
			c.noteCtx, c.parentErr, c.duration = child, ctx.Err(), d
		}
		c.mu.Unlock()
	}
	return child, cancel
}

func (c *issueNoteClock) assertNoteBound(t *testing.T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.noteCtx == nil || c.parentErr != nil || c.duration != 30*time.Second {
		t.Fatalf("note context was not independently bounded: %v, %v, %s", c.noteCtx, c.parentErr, c.duration)
	}
	if !errors.Is(c.noteCtx.Err(), context.Canceled) {
		t.Fatal("note context cancel was not released", c.noteCtx.Err())
	}
}

func TestE2EIssueCloseCancellationKeepsFailureNote(t *testing.T) {
	t.Parallel()
	for _, reviewed := range []bool{false, true} {
		t.Run(fmt.Sprintf("review=%t", reviewed), func(t *testing.T) {
			tasks := oneTask()
			last, stage, kind := "t1", "merge", graph.AttemptMerged
			if reviewed {
				tasks = twoReviewTasks()
				last, stage, kind = "goal-review", "goal_review", graph.ReviewPassed
			}
			f := newFixture(t, tasks, nil)
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			h := setIssueHost(f)
			h.cancelClose = cancel
			clock := &issueNoteClock{Clock: f.clock, request: ctx}
			f.e.deps.Clock = clock
			tick := func() {
				if err := f.e.Tick(ctx); err != nil && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
			if err := waitProgress(func() bool { return ctx.Err() != nil }, f.progress, tick, nil, waitWindow, 10*time.Minute); err != nil {
				t.Fatal(err)
			}
			f.waitJobs()
			task := f.task(last)
			if task.Status != graph.Done || task.MergedCommit == "" {
				t.Fatal(task)
			}
			if len(h.closes) != 1 || h.closes[0] != "Merged into main: "+task.MergedCommit {
				t.Fatal(h.closes)
			}
			assertIssueCloseNotes(t, f, last, stage, true)
			clock.assertNoteBound(t)
			requireText(t, f.log.String(), `"event":"close"`, `"exit":-1`)
			for i := 0; i < 3; i++ {
				f.tick()
			}
			f.e.mergedIssue(f.ctx, task, graph.Event{Kind: kind, Commit: task.MergedCommit})
			if len(h.closes) != 1 || f.task(last).Status != graph.Done {
				t.Fatal("close was retried or completion changed", h.closes)
			}
		})
	}
}
