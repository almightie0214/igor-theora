package flow

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestWorkContextSelectionCASAndReceiptFirstReplay(t *testing.T) {
	r, q := settlementFixture(t)
	if _, err := r.QueryWorkContextSelection(t.Context(), q.Project, q.WorkflowRun, q.SessionPurpose, q.ContextKey); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("query selected a Session", err)
	}
	c := SelectWorkContextCommand{Project: q.Project, CommandID: "select-A", Request: q, Session: "A", Preparation: "prepared-A", HandoffDigest: sha256.Sum256([]byte("handoff-A"))}
	a, err := r.SelectWorkContext(t.Context(), c)
	if err != nil || a.Session != "A" || a.Revision != 1 {
		t.Fatal(a, err)
	}
	loser := c
	loser.CommandID, loser.Session, loser.Preparation = "select-loser", "B", "prepared-B"
	loser.HandoffDigest = sha256.Sum256([]byte("handoff-B"))
	if _, err = r.SelectWorkContext(t.Context(), loser); !errors.Is(err, ErrStaleRun) {
		t.Fatal("same expected selection overwrote winner", err)
	}
	before := contextBindingFixtureSnapshot(t, r, q)
	stop := successResult(q)
	stop.Class, stop.Outcome, stop.Outputs = "parked", "", nil
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	again, err := r.SelectWorkContext(t.Context(), c)
	if err != nil || !reflect.DeepEqual(a, again) || contextBindingFixtureSnapshot(t, r, q) != before {
		t.Fatal("old success replay changed current selection", again, err)
	}
	loser.Expected = a
	if _, err = r.SelectWorkContext(t.Context(), loser); err == nil {
		t.Fatal("ended claim minted a fresh selection")
	}
}
