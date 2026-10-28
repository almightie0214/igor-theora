package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkBlockedInputOldRead(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	blockForMaestro(f, "t1", graph.NeedsInput)
	run := inboxMaestro(f, "t1", `{"action":"escalate","to":"human","reason":"Choose"}`)
	taskInputSQL(t, f, "DROP TRIGGER task_inputs_add; ALTER TABLE run_control DROP COLUMN task_inputs_active")
	s, err := store.OpenReadOnly(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	waiting, err := TaskHandoverWaiting(f.ctx, s, f.task("t1"), run)
	if err != nil || !waiting {
		t.Fatal("old read-only source lost handover", waiting, err)
	}
}

type blockedInputHead struct {
	Git
	change func()
}

func (g blockedInputHead) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	g.change()
	return g.Git.RemoteHead(ctx, remote, branch)
}

func checkBlockedInputAdmission(t *testing.T) {
	f, _ := blockedFixture(t, false)
	inboxMaestro(f, "t1", `{"action":"escalate","to":"human","reason":"Choose"}`)
	tellTaskInput(t, f, "old answer")
	f.e.deps.Git = blockedInputHead{Git: f.git, change: func() {
		if _, err := f.db.CloseGoal(f.ctx, "g1", "Done elsewhere", "human"); err != nil {
			t.Fatal(err)
		}
	}}
	if err := f.e.startMaestro(f.ctx); err != nil {
		t.Fatal("stale admission stopped engine", err)
	}
	rows := runsAt(f.runs("t1"), "maestro")
	if f.e.maestro != nil || len(rows) != 2 || rows[1].Status != "interrupted" || f.provider.count("t1/maestro") != 0 {
		t.Fatal("stale admission called provider", rows)
	}
	p, d := blockedInputPositions(t, f)
	if p != 0 || d != 0 {
		t.Fatal("stale admission consumed answer", p, d)
	}
}

func checkBlockedRetryCap(t *testing.T) {
	f, _ := blockedFixture(t, false)
	for range 2 {
		if err := f.db.Retry(f.ctx, ref(f.task("t1")), "maestro", "Different approach"); err != nil {
			t.Fatal(err)
		}
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		inboxFailRun(f, "t1", "review", graph.ReviewRejected)
		f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.ReviewRejected, MaxAttempts: 1})
	}
	blocking := MaestroBlockingRun(f.runs("t1")).ID
	inboxMaestro(f, "t1", `{"action":"escalate","to":"human","reason":"Choose"}`)
	tellTaskInput(t, f, "not an unlimited retry")
	run, input := bindBlockedInput(t, f, blocking)
	a := maestroActions{ctx: f.ctx, engine: f.e, task: ref(f.task("t1")), runID: run, inputID: input}
	if err := a.Retry(""); err == nil {
		t.Fatal("third retry accepted")
	}
	if err := a.GrantBudget("not a budget blockage"); err == nil {
		t.Fatal("tell granted budget for another cause")
	}
	if f.task("t1").Status != graph.Blocked {
		t.Fatal("refused action changed task")
	}
	p, d := blockedInputPositions(t, f)
	if p != 0 || d != 0 {
		t.Fatal("refused action consumed answer", p, d)
	}
}
