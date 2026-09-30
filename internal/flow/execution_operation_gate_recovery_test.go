package flow

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"testing"
)

func TestExecutionOperationFirstConfirmationAfterNormalSettlement(t *testing.T) {
	r, q, _ := confirmationGateFixture(t)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "gate", "gate-repository"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "gate", true); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, q, "gate")
	c := operationConfirmation(source)
	missing := c
	missing.Source = nil
	if _, err := r.ConfirmExecutionOperation(t.Context(), missing); !errors.Is(err, ErrInvalidResult) {
		t.Fatal("settled operation accepted first evidence without its source", err)
	}
	if _, err := r.ConfirmExecutionOperation(t.Context(), c); err != nil {
		t.Fatal("joined Gate could not record its first owner receipt", err)
	}
	after := readOperationSource(t, r, q, "gate")
	if after.Operation.State != "settled" || !bytes.Equal(after.Result, source.Result) || after.CurrentClaimToken != q.ClaimToken {
		t.Fatal("first confirmation changed result or claim", after)
	}
	refreshed := operationConfirmation(after)
	r = reopenOperationRuntime(t, r)
	refresh := readOperationSource(t, r, q, "gate")
	refreshed.Source = &refresh
	if out, err := r.ConfirmExecutionOperation(t.Context(), refreshed); err != nil || !out.Replayed {
		t.Fatal("runtime observation changed semantic receipt identity", out, err)
	}
	changed := refreshed
	changed.Receipt = sha256.Sum256([]byte("different owner receipt"))
	if _, err := r.ConfirmExecutionOperation(t.Context(), changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed receipt replayed", err)
	}
	forged := *refreshed.Source
	forged.Request.ClaimToken = "new-origin"
	changed = refreshed
	changed.Source = &forged
	if _, err := r.ConfirmExecutionOperation(t.Context(), changed); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal("changed original claim replayed", err)
	}
}

func TestExecutionOperationConfirmationReplaysRefreshedState(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "prepare", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	before := operationConfirmation(readOperationSource(t, r, q, "prepare"))
	if _, err := r.ConfirmExecutionOperation(t.Context(), before); err != nil {
		t.Fatal(err)
	}
	after := operationConfirmation(readOperationSource(t, r, q, "prepare"))
	if after.Operation.State == before.Operation.State {
		t.Fatal("fixture did not refresh observation")
	}
	if out, err := r.ConfirmExecutionOperation(t.Context(), after); err != nil || !out.Replayed {
		t.Fatal("settled observation prevented replay", out, err)
	}
}

func TestExecutionOperationGateProofDoesNotOverrideOtherUnknownEffects(t *testing.T) {
	for _, other := range []bool{false, true} {
		t.Run(map[bool]string{false: "sole-gate", true: "other-operation"}[other], func(t *testing.T) {
			r, q, _ := confirmationGateFixture(t)
			if ok, err := r.ReserveExecutionOperation(t.Context(), q, "gate", "gate-repository"); !ok || err != nil {
				t.Fatal(ok, err)
			}
			if err := r.SettleExecutionOperation(t.Context(), q, "gate", true); err != nil {
				t.Fatal(err)
			}
			if other {
				if ok, err := r.ReserveExecutionOperation(t.Context(), q, "process-extra", "gate-repository"); !ok || err != nil {
					t.Fatal(ok, err)
				}
				if err := r.SettleExecutionOperation(t.Context(), q, "process-extra", false); err != nil {
					t.Fatal(err)
				}
			}
			result := successResult(q)
			result.CommandID, result.ResultID = "owner-gate-stop", "owner-gate-stop"
			result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
			if _, err := r.Settle(t.Context(), result); err != nil {
				t.Fatal(err)
			}
			source := readOperationSource(t, r, q, "gate")
			if _, err := r.ConfirmExecutionOperation(t.Context(), operationConfirmation(source)); err != nil {
				t.Fatal(err)
			}
			err := r.store.write(t.Context(), func(tx *sql.Tx) error {
				confirmed, err := executionRecoveryConfirmed(t.Context(), tx, q.Project, q.RunID, source.ResultDigest[:])
				if err != nil || confirmed == other {
					t.Fatalf("owner effect proof: confirmed=%v, other=%v, error=%v", confirmed, other, err)
				}
				_, _, snapshot, err := loadDevelopmentSnapshot(t.Context(), tx, q)
				if err != nil {
					return err
				}
				for _, node := range snapshot.Units {
					if node.ID == q.WorkUnit && (node.EffectState == "settled") == other {
						t.Fatal("Gate receipt cleared unrelated uncertainty", node)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			after := readOperationSource(t, r, q, "gate")
			if !bytes.Equal(after.Result, source.Result) || after.ResultDigest != source.ResultDigest {
				t.Fatal("historical unknown result was rewritten")
			}
		})
	}
}
