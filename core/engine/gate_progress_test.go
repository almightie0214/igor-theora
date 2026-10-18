package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type progressGate struct {
	blocked, release chan struct{}
	clock            *testClock
	observe          bool
	tail             bool
}

func (g *progressGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	report := gate.Report{Passed: true, Affected: []string{"./a", "./b"}}
	for i, argv := range commands {
		p := gate.Progress{Step: i + 1, Steps: len(commands), Argv: argv}
		if i == 1 {
			p.Packages, p.Next = 2, "./a"
		}
		if g.observe {
			opts.Observe(p)
		}
		if i == 1 {
			g.clock.advance(time.Minute)
			p.Done, p.Next = 1, "./b"
			if g.observe {
				opts.Observe(p)
			}
			close(g.blocked)
			select {
			case <-g.release:
			case <-ctx.Done():
				return report, ctx.Err()
			}
		}
		result := gate.CommandResult{Argv: argv, Stdout: []byte("output\n"), Duration: time.Second}
		report.Commands = append(report.Commands, result)
		if g.observe && (!g.tail || i == 0) {
			p.Result = &result
			opts.Observe(p)
		}
	}
	return report, nil
}

func TestGateWritesProgressWhileRunning(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"candidate", "merged", "silent", "tail"} {
		t.Run(mode, func(t *testing.T) { checkGateWritesProgress(t, mode) })
	}
}

func checkGateWritesProgress(t *testing.T, mode string) {
	f := newFixture(t, oneTask(), nil)
	commands := [][]string{{"go", "build", "./..."}, {"go", "test", "./a", "./b"}}
	// Scripted execution does not need an affected selector in the definition.
	f.setGate([]string{"go", "build", "./..."}, []string{"go", "test", "./a", "./b"})
	g := &progressGate{blocked: make(chan struct{}), release: make(chan struct{}), clock: f.clock, observe: mode != "silent", tail: mode == "tail"}
	f.deps.Gate = g
	f.e = New(f.deps)
	task := f.task("t1")
	task.Attempt = 1
	ref := graph.TaskRef{GoalID: task.GoalID, ID: task.ID}
	a := &attemptState{task: task, round: 1, base: f.base, candidate: f.base, worktree: f.dir}
	merged := mode == "merged"
	if merged {
		a.worktree = filepath.Join(f.dir, "integration")
	}
	at := f.clock.Now().UTC().Format(time.RFC3339)
	finished := make(chan error, 1)
	go func() {
		finished <- f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.candidate, merged) })
	}()
	awaitSignal(t, g.blocked)
	run, err := f.db.LastRun(f.ctx, ref, "gate")
	if err != nil || run.Status != "running" {
		t.Fatalf("running=%+v err=%v", run, err)
	}
	if merged && !integrationGate(run) {
		t.Fatalf("not integration gate: %+v", run)
	}
	assertGateLiveProgress(t, run, at, mode != "silent")
	events, err := f.db.Events(f.ctx, run.ID)
	wantEvents := 1
	if mode == "silent" {
		wantEvents = 0
	}
	if err != nil || len(events) != wantEvents {
		t.Fatalf("live events=%+v err=%v", events, err)
	}
	if len(events) == 1 {
		assertGateEvent(t, events[0], commands[0])
	}
	select {
	case err := <-finished:
		t.Fatalf("gate returned early: %v", err)
	default:
	}
	close(g.release)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("gate did not return")
	}
	assertGateResults(t, f, run.ID, ref, commands, mode != "silent")
}

func assertGateLiveProgress(t *testing.T, run store.Run, at string, observed bool) {
	if !observed {
		if run.Progress != "" {
			t.Fatalf("silent progress=%q", run.Progress)
		}
		return
	}
	assertRunningProgress(t, run, at)
}

func assertRunningProgress(t *testing.T, run store.Run, at string) {
	var p struct {
		Step, Steps, Done, Packages, Failed int
		Next, Command, At                   string
	}
	if err := json.Unmarshal([]byte(run.Progress), &p); err != nil {
		t.Fatal(err)
	}
	if p.Step != 2 || p.Steps != 2 || p.Done != 1 || p.Packages != 2 || p.Failed != 0 || p.Next != "./b" || p.Command != "go test ./a" || p.At != at {
		t.Fatalf("progress=%+v", p)
	}
}

func assertGateEvent(t *testing.T, event store.Event, argv []string) {
	var command gate.CommandResult
	if err := json.Unmarshal([]byte(event.Payload), &command); err != nil {
		t.Fatal(err)
	}
	want := gate.CommandResult{Argv: argv, Stdout: []byte("output\n"), Duration: time.Second}
	if event.Kind != "tool_result" || !reflect.DeepEqual(command, want) {
		t.Fatalf("event=%+v command=%+v", event, command)
	}
}

func assertGateResults(t *testing.T, f *fixture, id int64, ref graph.TaskRef, commands [][]string, observed bool) {
	run, err := f.db.LastRun(f.ctx, ref, "gate")
	if err != nil || run.Status != "succeeded" || (run.Progress != "") != observed {
		t.Fatalf("finished=%+v err=%v", run, err)
	}
	events, err := f.db.Events(f.ctx, id)
	if err != nil || len(events) != len(commands) {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	var result struct {
		Commands []struct {
			Argv        []string
			OutputEvent int `json:"output_event"`
		}
		Passed   bool
		Affected []string
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Passed || len(result.Commands) != len(commands) || !reflect.DeepEqual(result.Affected, []string{"./a", "./b"}) {
		t.Fatalf("result=%+v", result)
	}
	for i, event := range events {
		assertGateEvent(t, event, commands[i])
		if result.Commands[i].OutputEvent != i+1 || !reflect.DeepEqual(result.Commands[i].Argv, commands[i]) {
			t.Fatalf("records=%+v", result.Commands)
		}
	}
}
