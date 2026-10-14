package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func readTouchWaits(t *testing.T, f *fixture) map[string][]string {
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state"))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		TouchWaits map[string][]string `json:"touch_waits"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if state.TouchWaits == nil {
		t.Fatalf("touch_waits is not an object: %s", data)
	}
	return state.TouchWaits
}

func wantTouchWaits(t *testing.T, f *fixture, want map[string][]string) {
	got := readTouchWaits(t, f)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("touch_waits = %v; want %v", got, want)
	}
	f.e.stateMu.Lock()
	defer f.e.stateMu.Unlock()
	if !reflect.DeepEqual(f.e.state.TouchWaits, want) {
		t.Fatalf("memory = %v; want %v", f.e.state.TouchWaits, want)
	}
}

func addTouchGoal(t *testing.T, f *fixture, ids []string, touches []string) {
	tasks := []graph.Task{}
	for _, id := range ids {
		tasks = append(tasks, graph.Task{GoalID: "x", ID: id, Title: id, Spec: "Implement " + id, Status: graph.Pending, Touches: touches})
	}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "x", Title: "X", Spec: "Task waits", Issue: 10}, tasks, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAdmitRecordsTouchWaits(t *testing.T) {
	t.Parallel()
	t.Run("completion", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, controlTasks("r"), nil)
		entered, release := holdControlTask(f, "r")
		xEntered, _ := holdControlTask(f, "x")
		f.tick()
		awaitSignal(t, entered)
		addTouchGoal(t, f, []string{"x"}, []string{"r.txt", "x.txt"})
		f.tick()
		wantTouchWaits(t, f, map[string][]string{"x/x": {"g1/r"}})
		close(release)
		f.until(func() bool { return f.task("r").Status == graph.Done && f.e.active[taskKey{"x", "x"}] != nil })
		awaitSignal(t, xEntered)
		wantTouchWaits(t, f, map[string][]string{})
	})
	for _, limit := range []int{1, 2} {
		t.Run(map[int]string{1: "full slots", 2: "one slot"}[limit], func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, controlTasks("r"), nil)
			f.deps.Limits.MaxParallelTasks = limit
			f.e = New(f.deps)
			entered, _ := holdControlTask(f, "r")
			pEntered, _ := holdControlTask(f, "p")
			holdControlTask(f, "q")
			f.tick()
			awaitSignal(t, entered)
			addTouchGoal(t, f, []string{"p", "q"}, []string{"p.txt", "q.txt"})
			f.tick()
			want := map[string][]string{}
			if limit == 2 {
				awaitSignal(t, pEntered)
				want["x/q"] = []string{"x/p"}
			}
			wantTouchWaits(t, f, want)
			if limit == 1 && f.e.active[taskKey{"x", "p"}] != nil {
				t.Fatal("P started with no slot")
			}
			if f.e.active[taskKey{"x", "q"}] != nil {
				t.Fatal("Q started")
			}
		})
	}
	for _, mode := range []string{"stopping", "stopped", "error", "backoff"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, controlTasks("r"), nil)
			entered, _ := holdControlTask(f, "r")
			f.tick()
			awaitSignal(t, entered)
			addTouchGoal(t, f, []string{"x"}, []string{"r.txt"})
			f.tick()
			wantTouchWaits(t, f, map[string][]string{"x/x": {"g1/r"}})
			switch mode {
			case "stopping":
				f.e.stopping = true
			case "stopped":
				setControl(t, f, store.ControlStopped, "")
			case "error":
				ctx, cancel := context.WithCancel(f.ctx)
				cancel()
				if err := f.e.Tick(ctx); err != context.Canceled {
					t.Fatal(err)
				}
				wantTouchWaits(t, f, map[string][]string{})
				return
			case "backoff":
				f.e.startAfter = f.clock.Now().Add(f.deps.Limits.ProviderBackoffInitial)
			}
			f.tick()
			want := map[string][]string{}
			if mode == "backoff" {
				want["x/x"] = []string{"g1/r"}
			}
			wantTouchWaits(t, f, want)
		})
	}
}

func TestTouchWaitsAfterAdmit(t *testing.T) {
	t.Parallel()
	p := graph.TaskRef{GoalID: "x", ID: "p", Touches: []string{"a"}}
	q := graph.TaskRef{GoalID: "x", ID: "q", Touches: []string{"a/b"}}
	r := graph.Task{GoalID: "r", ID: "r", Touches: []string{"a"}}
	for _, startedP := range []bool{false, true} {
		started := func(ref graph.TaskRef) bool { return ref.ID == "p" && startedP }
		want := map[string][]string{}
		if startedP {
			want["x/q"] = []string{"x/p"}
		}
		if got := touchWaitsAfterAdmit([]graph.TaskRef{p, q}, nil, started, nil); !reflect.DeepEqual(got, want) {
			t.Fatal(startedP, got)
		}
		want = map[string][]string{"x/q": {"r/r"}}
		if got := touchWaitsAfterAdmit([]graph.TaskRef{q}, []graph.Task{r}, started, nil); !reflect.DeepEqual(got, want) {
			t.Fatal(startedP, got)
		}
	}
}
