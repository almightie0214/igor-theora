package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestWaitProgressStepsOnSignals(t *testing.T) {
	for _, signal := range []string{"wake", "progress"} {
		t.Run(signal, func(t *testing.T) {
			t.Parallel()
			wake := make(chan struct{}, 1)
			steps, value, checks := 0, 0, 0
			var quiet <-chan time.Time
			sent := false
			check := func() bool {
				checks++
				if !sent {
					select {
					case <-quiet:
						if steps != 1 {
							t.Fatalf("quiet steps=%d, want 1", steps)
						}
						if signal == "wake" {
							wake <- struct{}{}
						} else {
							value--
						}
						sent = true
					default:
					}
					return false
				}
				if steps != 2 {
					t.Fatalf("%s did not step on the next poll: steps=%d", signal, steps)
				}
				return true
			}
			err := waitProgress(check, func() int { return value }, func() {
				steps++
				if steps == 1 {
					quiet = time.After(300 * time.Millisecond)
				}
			}, wake, 10*time.Second, 15*time.Second)
			if err != nil || steps != 2 || checks < 2 {
				t.Fatalf("err=%v steps=%d checks=%d", err, steps, checks)
			}
		})
	}
	t.Run("fallback", func(t *testing.T) {
		t.Parallel()
		steps := 0
		var ended time.Time
		err := waitProgress(func() bool { return steps == 2 }, func() int { return 0 }, func() {
			steps++
			if steps == 1 {
				ended = <-time.After(0)
			} else if elapsed := time.Since(ended); elapsed < time.Second {
				t.Fatalf("fallback step after %s, want at least 1s", elapsed)
			}
		}, make(chan struct{}, 1), 10*time.Second, 15*time.Second)
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("one follow-up only", func(t *testing.T) {
		t.Parallel()
		steps, value := 0, 0
		var quiet <-chan time.Time
		check := func() bool {
			select {
			case <-quiet:
				return true
			default:
				return false
			}
		}
		err := waitProgress(check, func() int { return value }, func() {
			steps++
			value++ // A repeated warning changes progress on every tick.
			if steps == 1 {
				quiet = time.After(300 * time.Millisecond)
			}
		}, make(chan struct{}, 1), 10*time.Second, 15*time.Second)
		if err != nil || steps != 2 {
			t.Fatalf("err=%v steps=%d, want exactly the first and one follow-up", err, steps)
		}
	})
}

func TestUntilTicksOnEvents(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	ticks := 0
	f.deps.AfterTick = func() { ticks++ }
	f.e = New(f.deps)
	f.done()
	t.Logf("oneTask lifecycle ticks=%d", ticks)
	// Measured before: 65 ticks; with event-driven waiting: 7. Allow twice that.
	if ticks > 14 {
		t.Fatalf("oneTask lifecycle ticks=%d, want at most 14", ticks)
	}
}

func TestWaitProgressFailsOnlyWithoutProgress(t *testing.T) {
	t.Run("slow with progress", func(t *testing.T) {
		start := <-time.After(0)
		progress := func() int { return int(time.Since(start) / (20 * time.Millisecond)) }
		err := waitProgress(func() bool { return time.Since(start) >= 300*time.Millisecond },
			progress, func() {}, nil, 50*time.Millisecond, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
			t.Fatalf("condition returned early after %s", elapsed)
		}
	})
	t.Run("stalled", func(t *testing.T) {
		start := <-time.After(0)
		steps := 0
		err := waitProgress(func() bool { return false }, func() int { return 1 },
			func() { steps++ }, nil, 50*time.Millisecond, 2*time.Second)
		var stopped errNoProgress
		if !errors.As(err, &stopped) {
			t.Fatalf("got %v, want errNoProgress", err)
		}
		elapsed := time.Since(start)
		if elapsed < 50*time.Millisecond || elapsed > 500*time.Millisecond {
			t.Fatalf("no progress took %s, want approximately 50ms", elapsed)
		}
		if stopped.idle < 50*time.Millisecond || steps < 2 {
			t.Fatalf("idle=%s steps=%d", stopped.idle, steps)
		}
	})
	t.Run("limit with progress", func(t *testing.T) {
		start := <-time.After(0)
		progress := func() int { return int(time.Since(start) / (20 * time.Millisecond)) }
		err := waitProgress(func() bool { return false }, progress, func() {},
			nil, 50*time.Millisecond, 200*time.Millisecond)
		var stopped errWaitLimit
		if !errors.As(err, &stopped) {
			t.Fatalf("got %v, want errWaitLimit", err)
		}
		if elapsed := time.Since(start); elapsed < 200*time.Millisecond || elapsed > time.Second {
			t.Fatalf("wait limit took %s, want approximately 200ms", elapsed)
		}
		if stopped.idle >= 50*time.Millisecond {
			t.Fatalf("progress stopped for %s before the limit", stopped.idle)
		}
	})
}

func TestWaitProgressTracksLastChange(t *testing.T) {
	start := <-time.After(0)
	// A decreasing value is also a change. Stop changing after 100ms.
	progress := func() int {
		elapsed := time.Since(start)
		if elapsed >= 100*time.Millisecond {
			return -5
		}
		return -int(elapsed / (20 * time.Millisecond))
	}
	err := waitProgress(func() bool { return false }, progress, func() {},
		nil, 50*time.Millisecond, 2*time.Second)
	var stopped errNoProgress
	if !errors.As(err, &stopped) {
		t.Fatalf("got %v, want errNoProgress", err)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond || elapsed > time.Second {
		t.Fatalf("stopped after %s, want 50ms after last change at 100ms", elapsed)
	}
	if stopped.idle < 50*time.Millisecond || stopped.idle > time.Since(start)-100*time.Millisecond {
		t.Fatalf("last progress elapsed time = %s, want measured from last change, not start", stopped.idle)
	}
}

func TestWaitProgressStepsBeforeCheck(t *testing.T) {
	t.Parallel()
	steps := 0
	err := waitProgress(func() bool { return steps == 1 }, func() int { return 0 },
		func() { steps++ }, nil, 50*time.Millisecond, 200*time.Millisecond)
	if err != nil || steps != 1 {
		t.Fatalf("err=%v steps=%d, want immediate success after one step", err, steps)
	}
}

func TestUntilReportsProgressKind(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		kind string
		idle string
	}{
		{"stalled", errNoProgress{window: 50 * time.Millisecond, idle: 55 * time.Millisecond}, "no progress for 50ms", "last progress 55ms ago"},
		{"limit", errWaitLimit{limit: 200 * time.Millisecond, idle: 15 * time.Millisecond}, "wait limit 200ms exceeded", "last progress 15ms ago"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := graph.Task{ID: "t1", Status: graph.Running}
			message := untilMessage(tc.err, task, "stage started")
			for _, text := range []string{"engine condition timed out (", tc.kind, tc.idle, "tasks=", "t1", "running", "logs=stage started"} {
				if !strings.Contains(message, text) {
					t.Errorf("message %q missing %q", message, text)
				}
			}
			if !strings.Contains(message, tc.err.Error()) {
				t.Errorf("message %q missing complete timing diagnostic %q", message, tc.err)
			}
		})
	}
}

func TestFixtureProgressUsesLogsAndRequests(t *testing.T) {
	t.Parallel()
	f := &fixture{log: &testLog{}, provider: &testProvider{counts: make(map[string]int)}}
	if got := f.progress(); got != 0 {
		t.Fatalf("initial progress = %d", got)
	}
	if _, err := f.log.Write([]byte("stage started\n")); err != nil {
		t.Fatal(err)
	}
	if got := f.progress(); got != len("stage started\n") {
		t.Fatalf("log progress = %d", got)
	}
	req := codex.Request{Model: "implementer", Items: []codex.Item{{Text: "ID: t1"}}}
	for i := 1; i <= 2; i++ {
		if _, err := f.provider.Complete(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		if got := f.progress(); got != len("stage started\n")+i {
			t.Fatalf("progress after request %d = %d", i, got)
		}
	}
}
