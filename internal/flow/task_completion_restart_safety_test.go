package flow

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestTaskCompletionRestartRejectsStaleOrUntrustedEvidence(t *testing.T) {
	for name, change := range map[string]func(*TaskCompletionRecoveryCommand){
		"graph":  func(c *TaskCompletionRecoveryCommand) { c.ExpectedRevision.Revision++ },
		"intent": func(c *TaskCompletionRecoveryCommand) { c.IntentDigest[0]++ },
		"path":   func(c *TaskCompletionRecoveryCommand) { c.PathReference += "stale" },
		"scope":  func(c *TaskCompletionRecoveryCommand) { c.ScopeRevision++ },
		"hold":   func(c *TaskCompletionRecoveryCommand) { c.HoldGeneration++ },
		"source": func(c *TaskCompletionRecoveryCommand) { c.ResultDigest[0]++ },
		"owner":  func(c *TaskCompletionRecoveryCommand) { c.OwnerEvidence = nil },
		"runs": func(c *TaskCompletionRecoveryCommand) {
			c.OwnerEvidence.Sources = []WorkRecoverySource{{Node: string(c.SourceNode), Runs: []string{"foreign-run"}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, c, _ := taskCompletionRestartFixture(t)
			before := developmentCounts(t, r)
			change(&c)
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("invalid recovery admitted")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("rejected recovery changed history")
			}
		})
	}
	r, c, _ := taskCompletionRestartFixture(t)
	raw, _ := json.Marshal(c)
	var wire TaskCompletionRecoveryCommand
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecoverTaskCompletion(t.Context(), wire); !errors.Is(err, ErrExecutionResumeBlocked) {
		t.Fatal("wire input acquired owner authority", err)
	}
}

func TestTaskCompletionRestartReplayAndCompetingDecision(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	first, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	other := c
	other.CommandID += "-competing"
	if _, err = r.RecoverTaskCompletion(t.Context(), other); !errors.Is(err, ErrRevisionConflict) {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	lookup, found, err := r.LookupTaskCompletionRecovery(t.Context(), c)
	if err != nil || !found || !reflect.DeepEqual(first, lookup) {
		t.Fatal("replay lookup required live owner observation", lookup, found, err)
	}
	replay, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil || !reflect.DeepEqual(first, replay) || !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("lost-response replay changed attempt", replay, err)
	}
}

func TestTaskCompletionRestartRejectsHeldOrUsedClosure(t *testing.T) {
	for _, name := range []string{"hold", "active", "accepted", "publication", "analysis-active"} {
		t.Run(name, func(t *testing.T) {
			r, c, analysis := taskCompletionRestartFixture(t)
			if name == "hold" {
				_, err := r.StopExecution(t.Context(), ownerWakeCaller(ExecutionRequest{Project: c.Project}), StopExecutionCommand{Target: ExecutionTarget{Project: c.Project, Goal: c.Goal, Task: c.Task}, CommandID: "hold-recovery", Reason: "stop"})
				if err != nil {
					t.Fatal(err)
				}
			} else {
				node, state := NodeID("B-finalize"), NodeRunning
				if name == "accepted" {
					state = NodeSucceeded
				}
				if name == "publication" {
					node, state = NodeID(DevelopmentPublish), NodeSucceeded
				}
				if name == "analysis-active" {
					node = analysis
				}
				if _, err := r.store.db.Exec(`UPDATE flow_nodes SET state=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, state, c.Project, c.ExpectedRevision.ID, c.ExpectedRevision.Revision, node); err != nil {
					t.Fatal(err)
				}
			}
			before := developmentCounts(t, r)
			if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
				t.Fatal("unsafe closure retired")
			}
			if !reflect.DeepEqual(before, developmentCounts(t, r)) {
				t.Fatal("unsafe retirement wrote partial evidence")
			}
		})
	}
}

func TestTaskCompletionRestartKeepsExhaustedRetryAllowance(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	if _, err := r.store.db.Exec(`UPDATE flow_nodes SET retry_count=2 WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, c.Project, c.ExpectedRevision.ID, c.ExpectedRevision.Revision, c.SourceNode); err != nil {
		t.Fatal(err)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	var used int
	if err = r.store.db.QueryRow(`SELECT retry_count FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, c.Project, out.Revision.ID, out.Revision.Revision, out.Implement).Scan(&used); err != nil || used != 2 {
		t.Fatal("retry allowance reset", used, err)
	}
}

func TestTaskCompletionRecoveryReceiptFailureRollsBackRevision(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_fresh_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='fresh-recovery' BEGIN SELECT RAISE(ABORT,'receipt fault'); END`); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
		t.Fatal("receipt fault accepted")
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("fresh graph escaped receipt rollback")
	}
	b := mustQueryBundle(t, r, c.Project, c.Goal)
	if lineageTask(b, c.Task).Graph.Revision != c.ExpectedRevision {
		t.Fatal("current revision advanced on failed commit")
	}
}
