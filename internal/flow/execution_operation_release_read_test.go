package flow

import (
	"bytes"
	"testing"
)

func TestExecutionOperationReleaseReadAuthenticatesEvidence(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	command := releaseOperationCommand(q, "process-original", "repo")
	source := readOperationSource(t, r, q, command.OperationID)
	if found, err := r.ExecutionOperationResourcesReleased(t.Context(), source, command.Receipt); found || err != nil {
		t.Fatal("missing release", found, err)
	}
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"key", "origin", "request", "receipt", "stored-key", "stored-claim"} {
		t.Run(field, func(t *testing.T) {
			bad, digest := source, command.Receipt
			switch field {
			case "key":
				bad.Operation.Key = "other"
			case "origin":
				bad.OriginClaim = []byte(`{}`)
			case "request":
				bad.Request.Task = "other"
			case "receipt":
				digest[0] ^= 1
			case "stored-key":
				assertReleaseEvidenceImmutable(t, r, q, "effect_key", "other")
				return
			case "stored-claim":
				assertReleaseEvidenceImmutable(t, r, q, "claim", []byte(`{}`))
				return
			}
			if found, err := r.ExecutionOperationResourcesReleased(t.Context(), bad, digest); found || err == nil {
				t.Fatal("forged release authenticated", found, err)
			}
		})
	}
	if found, err := r.ExecutionOperationResourcesReleased(t.Context(), source, command.Receipt); !found || err != nil {
		t.Fatal("exact release rejected", found, err)
	}
}

func assertReleaseEvidenceImmutable(t *testing.T, r Root, q ExecutionRequest, column string, value any) {
	t.Helper()
	if _, err := r.store.db.Exec("UPDATE flow_execution_operation_releases SET "+column+"=? WHERE project=? AND run_id=?", value, q.Project, q.RunID); err == nil {
		t.Fatal("immutable release evidence was changed")
	}
}

func TestExecutionOperationReleaseReadPreservesPhysicalLifetimes(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	command := releaseOperationCommand(q, "process-original", "repo")
	if err := r.ReleaseExecutionOperationResources(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	r = reopenOperationRuntime(t, r)
	approveClaimFixture(t, r, q.Project)
	source := readOperationSource(t, r, q, command.OperationID)
	if err := r.BeginExecutionOperationRecovery(t.Context(), source, q.Resources); err != nil {
		t.Fatal(err)
	}
	assertReleaseReadUnchanged(t, r, source, command)
	c.CommandID = "during-release-read"
	blocked, err := r.Claim(t.Context(), operationClaimScope(t, r, c))
	if err != nil || blocked.Request != nil || blocked.Reason != "resource_wait" {
		t.Fatal("read released current native recovery", blocked, err)
	}
	if err := r.EndExecutionOperationRecovery(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "after-release-read-join"
	next := claimOperation(t, r, c)
	reserveOperation(t, r, next, "process-next", "repo")
	assertReleaseReadUnchanged(t, r, source, command)
	if err := r.ValidateExecutionOperation(t.Context(), next, "process-next", "repo"); err != nil {
		t.Fatal("late original read released successor", err)
	}
	if _, err := r.ConfirmExecutionOperation(t.Context(), operationConfirmation(source)); err != nil {
		t.Fatal("read prevented later semantic confirmation", err)
	}
}

func assertReleaseReadUnchanged(t *testing.T, r Root, source ExecutionOperationSource, command ReleaseExecutionOperationResourcesCommand) {
	t.Helper()
	before := queryCounts(t, r)
	beforeDigest, beforeCommand := releaseCommandBytes(t, r, command)
	if found, err := r.ExecutionOperationResourcesReleased(t.Context(), source, command.Receipt); !found || err != nil {
		t.Fatal(found, err)
	}
	if after := queryCounts(t, r); after != before {
		t.Fatal("read changed durable record counts", before, after)
	}
	afterDigest, afterCommand := releaseCommandBytes(t, r, command)
	if !bytes.Equal(beforeDigest, afterDigest) || !bytes.Equal(beforeCommand, afterCommand) {
		t.Fatal("read changed original receipt bytes or digest")
	}
	current := readOperationSource(t, r, source.Request, source.Operation.ID)
	if current.Operation.State != "unknown" || !bytes.Equal(current.OriginClaim, source.OriginClaim) {
		t.Fatal("read changed original unknown history", current)
	}
}

func releaseCommandBytes(t *testing.T, r Root, command ReleaseExecutionOperationResourcesCommand) ([]byte, []byte) {
	t.Helper()
	var digest, raw []byte
	if err := r.store.db.QueryRow(`SELECT payload_digest,result_identity FROM flow_receipts WHERE project=? AND command_id=?`, command.Request.Project, command.CommandID).Scan(&digest, &raw); err != nil {
		t.Fatal(err)
	}
	return digest, raw
}
