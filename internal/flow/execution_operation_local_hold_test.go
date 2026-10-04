package flow

import (
	"database/sql"
	"errors"
	"sync"
	"testing"
)

func TestOperationLiveGuardAndHistoricalSQLHaveDistinctAuthority(t *testing.T) {
	for _, original := range []string{"process-original", "file-original", "gate"} {
		for _, state := range []string{"active", "unknown", "settled", "released"} {
			if original == "gate" && state == "released" {
				continue
			} // Gate has no native local-release contract.
			t.Run(original+"/"+state, func(t *testing.T) {
				r, _, c := operationFixture(t)
				q := claimOperation(t, r, c)
				c.CommandID = "other"
				other := claimOperation(t, r, c)
				prepareLocalHoldState(t, r, q, original, state)
				allowed := state != "active"
				for _, id := range []string{"process-next", "file-next", "gate"} {
					for _, update := range []bool{false, true} {
						err := operationSQLHoldProbe(t, r, other, id, update)
						if err != nil {
							t.Fatal("history row incorrectly imposes occupancy", id, update, err)
						}
					}
					ok, err := r.ReserveExecutionOperation(t.Context(), other, id, "repo")
					if ok != allowed || (allowed && err != nil) {
						t.Fatal("Go reservation mismatch", id, ok, err)
					}
					if !allowed && state == "unknown" && !errors.Is(err, ErrOperationProtected) {
						t.Fatal("unknown owner failed open", err)
					}
					if ok {
						if err := r.SettleExecutionOperation(t.Context(), other, id, true); err != nil {
							t.Fatal(err)
						}
					}
				}
			})
		}
	}
}

func prepareLocalHoldState(t *testing.T, r Root, q ExecutionRequest, id, state string) {
	t.Helper()
	reserveOperation(t, r, q, id, "repo")
	if state == "released" {
		if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, id, "repo")); err != nil {
			t.Fatal(err)
		}
	} else if state != "active" {
		if err := r.SettleExecutionOperation(t.Context(), q, id, state == "settled"); err != nil {
			t.Fatal(err)
		}
	}
}

func operationSQLHoldProbe(t *testing.T, r Root, q ExecutionRequest, id string, update bool) error {
	t.Helper()
	rollback := errors.New("rollback successful probe")
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		state := "active"
		if update {
			state = "settled"
		}
		if _, err := tx.Exec(`INSERT INTO flow_execution_operations VALUES(?,?,?,?,?,?)`, q.Project, q.RunID, id, "repo", canonicalJSON(q), state); err != nil {
			return err
		}
		if update {
			if _, err := tx.Exec(`UPDATE flow_execution_operations SET state='active' WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, id); err != nil {
				return err
			}
		}
		return rollback
	})
	if errors.Is(err, rollback) {
		return nil
	}
	return err
}

func TestReleasedProcessLateReceiptRacesNewWriters(t *testing.T) {
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	c.CommandID = "other"
	b := claimOperation(t, r, c)
	reserveOperation(t, r, a, "process-original", "repo")
	command := releaseOperationCommand(a, "process-original", "repo")
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var acquired [2]bool
	var errs [3]error
	for i, q := range []ExecutionRequest{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			acquired[i], errs[i] = r.ReserveExecutionOperation(t.Context(), q, "process-next", "repo")
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		command.CommandID = "late-cleanup"
		errs[2] = r.ReleaseExecutionOperationResources(t.Context(), command)
	}()
	wg.Wait()
	if acquired[0] == acquired[1] || errors.Join(errs[:]...) != nil {
		t.Fatal("late receipt changed single-writer admission", acquired, errs)
	}
	winner := a
	if acquired[1] {
		winner = b
	}
	if err := r.ValidateExecutionOperation(t.Context(), winner, "process-next", "repo"); err != nil {
		t.Fatal("late receipt removed new writer", err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), a, "process-original", "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("original call replayed", ok, err)
	}
	if source := readOperationSource(t, r, a, "process-original"); source.Operation.State != "unknown" {
		t.Fatal("old outcome changed", source.Operation)
	}
}
