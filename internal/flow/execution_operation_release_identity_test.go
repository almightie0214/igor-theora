package flow

import (
	"errors"
	"testing"
)

func TestExecutionOperationReleaseAuthenticatesExactOriginal(t *testing.T) {
	for _, mode := range []string{"claim", "key", "receipt", "native", "source-event"} {
		t.Run(mode, func(t *testing.T) {
			r, _, c := operationFixture(t)
			q := claimOperation(t, r, c)
			reserveOperation(t, r, q, "file-original", "repo")
			command := releaseOperationCommand(q, "file-original", "repo")
			switch mode {
			case "claim":
				command.Request.WorkUnit = "forged"
			case "key":
				command.Key = "foreign"
			case "receipt":
				command.Receipt = [32]byte{}
			case "native":
				command.OperationID = "gate"
			case "source-event":
				command.Request.WorkUnit = "forged"
				if _, err := r.store.db.Exec(`UPDATE flow_execution_operations SET claim=?`, canonicalJSON(command.Request)); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.ReleaseExecutionOperationResources(t.Context(), command); err == nil {
				t.Fatal("invalid release accepted", mode)
			}
			var count int
			if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operation_releases`).Scan(&count); err != nil || count != 0 {
				t.Fatal("invalid receipt changed resource hold", count, err)
			}
		})
	}
}

func TestExecutionOperationReleaseReplayAfterRestart(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "file-original", "repo")
	command := releaseOperationCommand(q, "file-original", "repo")
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "file-original", "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("released exact original identity was redispatched", ok, err)
	}
	r = reopenOperationRuntime(t, r)
	approveClaimFixture(t, r, q.Project)
	c.CommandID = "reopen-cleanup"
	current := claimOperation(t, r, c)
	reserveOperation(t, r, current, "process-next", "repo")
	if err := r.ValidateExecutionProcessAvailable(t.Context(), current, "process-next", "repo"); err != nil {
		t.Fatal("current process blocked its own authorization", err)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal("cleanup replay after restart failed", err)
	}
	command.CommandID = "same-original-cleanup"
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal("exact receipt under new command failed", err)
	}
	command.CommandID, command.Receipt[0] = "changed-cleanup", command.Receipt[0]^1
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("conflicting digest accepted", err)
	}
	if err := r.ValidateExecutionOperation(t.Context(), current, "process-next", "repo"); err != nil {
		t.Fatal("old receipt removed current reservation", err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "file-original", "repo"); ok || !errors.Is(err, ErrStaleRun) {
		t.Fatal("released original stale claim regained authority", ok, err)
	}
}

func TestExecutionOperationReleaseDoesNotBlockIndependentScope(t *testing.T) {
	r, _, c := operationFixture(t)
	c.Resources["n-b"] = ExecutionResources{WritePaths: c.Resources["n-b"].WritePaths, OperationKeys: []string{"independent"}}
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	c.CommandID = "independent-task"
	other := claimOperation(t, r, c)
	reserveOperation(t, r, other, "process-other", "independent")
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), other, "process-other", "independent"); err != nil {
		t.Fatal("unknown remote effect blocked independent scope", err)
	}
	if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state='pending' WHERE project=? AND current_execution=?", other.Project, other.RunID); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), other, "process-other", "independent"); !errors.Is(err, ErrStaleRun) {
		t.Fatal("expired process claim remained authorized", err)
	}
	if err := r.ValidateExecutionOperationAvailable(t.Context(), other, "independent"); !errors.Is(err, ErrStaleRun) {
		t.Fatal("expired file claim remained authorized", err)
	}
}

func TestExecutionOperationReleaseRollsBackOnReceiptFailure(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	command := releaseOperationCommand(q, "process-original", "repo")
	if _, err := r.store.db.Exec(`CREATE TRIGGER fail_release_receipt BEFORE INSERT ON flow_receipts
 WHEN NEW.command_id='cleanup-process-original' BEGIN SELECT RAISE(ABORT,'lost cleanup receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err == nil {
		t.Fatal("failed durable receipt accepted")
	}
	source := readOperationSource(t, r, q, "process-original")
	if source.Operation.State != "active" {
		t.Fatal("failed release changed original state", source.Operation)
	}
	if err := r.ValidateExecutionOperationAvailable(t.Context(), q, "repo"); !errors.Is(err, ErrOperationContended) {
		t.Fatal("failed release freed resource", err)
	}
	if _, err := r.store.db.Exec(`DROP TRIGGER fail_release_receipt`); err != nil {
		t.Fatal(err)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal("cleanup retry failed", err)
	}
}
