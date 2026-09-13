package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

var ErrConflictRepair = errors.New("conflict_repair_admission_rejected")

// ConflictRepairPolicy is pinned by trusted graph publication, never by a proposal.
// MaxRepairs is a Task-wide admission budget in addition to template MaxRounds.
type ConflictRepairPolicy struct {
	PrerequisiteRecovery                                                 bool `json:",omitempty"`
	PolicyReference, ScopeReference, AuthorityReference, BudgetReference string
	MaxRepairs                                                           uint32
	Allowed                                                              []ConflictRepairAction
}

// ConflictRepairMaterial retains the exact command and immutable implementation
// input. Studio must still authenticate PreviousRun/Lane, authority and cumulative
// usage at admission; this record cannot grant a fresh budget or checkpoint.
type ConflictRepairMaterial struct {
	Command              ConflictRepairCommand
	Source               IntegrationConflictNotification
	Implementation       ArtifactBinding
	ImplementationDigest [32]byte
}

type ConflictRepairReceipt struct {
	Notification string
	Action       ConflictRepairAction
	Revision     GraphRevision
	Nodes        []NodeID
}

func validateRepairCommand(c ConflictRepairCommand) error {
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return err
	}
	copy := c
	copy.CommandID, copy.Digest = "", [32]byte{}
	digest := sha256.Sum256(canonicalJSON(copy))
	if digest != c.Digest || c.CommandID != c.Incident+"/repair/"+hex.EncodeToString(digest[:]) {
		return ErrConflictRepair
	}
	for _, value := range []string{string(c.Goal), string(c.Task), c.Incident, c.Notification, c.Reason} {
		if !validIntegrationTarget(value) {
			return ErrConflictRepair
		}
	}
	return nil
}

// ApplyConflictRepair installs only a bounded template delta. Source, policy,
// effects, accepted proposal, graph CAS, event and receipts share one transaction.
// No model, Git operation, or Studio/Maestro store access occurs under this lock.
func (r Root) ApplyConflictRepair(ctx context.Context, c ConflictRepairCommand) (ConflictRepairReceipt, error) {
	var out ConflictRepairReceipt
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateRepairCommand(c); err != nil {
		return out, err
	}
	digest := commandDigest("conflict_repair", c)
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		var raw, prior []byte
		err = tx.QueryRowContext(ctx, "SELECT digest,evidence FROM flow_conflict_repairs WHERE project=? AND identity=?", c.Project, c.Notification).Scan(&prior, &raw)
		if err == nil {
			if !equalDigest(prior, c.Digest) {
				return ErrIdempotencyConflict
			}
			if err := json.Unmarshal(raw, &out); err != nil {
				return err
			}
		} else if errors.Is(err, sql.ErrNoRows) {
			if r.store.runtime.epoch == 0 {
				return ErrRuntimeUnavailable
			}
			out, err = applyConflictRepair(ctx, tx, c, r.store.runtime.policy.Capacity)
			if err != nil {
				return err
			}
		} else {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, c.Notification, "", digest, out)
	})
	if err != nil {
		return ConflictRepairReceipt{}, err
	}
	return out, nil
}

func applyConflictRepair(ctx context.Context, tx *sql.Tx, c ConflictRepairCommand, capacity int) (ConflictRepairReceipt, error) {
	var out ConflictRepairReceipt
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_integration_conflicts WHERE project=? AND identity=?", c.Project, c.Notification).Scan(&raw); err != nil {
		return out, err
	}
	var n IntegrationConflictNotification
	if err := json.Unmarshal(raw, &n); err != nil {
		return out, err
	}
	q := ExecutionRequest{Project: c.Project, Goal: c.Goal, Task: c.Task, Node: n.Node, RunID: n.RunID}
	b, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return out, err
	}
	analysis, material, err := validateRepairAdmission(ctx, tx, c, n, g, snapshot)
	if err != nil {
		return out, err
	}
	out = ConflictRepairReceipt{Notification: n.Identity, Action: c.Action, Revision: g.Revision}
	if c.Action != ConflictPark && c.Action != ConflictUserDecision {
		next, plan, err := buildConflictRepair(b, g, snapshot, analysis, material)
		if err != nil {
			return out, err
		}
		q.ExecutionGraph = g.Revision
		if err := persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
			return out, err
		}
		if err := settleProjections(ctx, tx, q, capacity); err != nil {
			return out, err
		}
		out.Revision = lineageTask(next, c.Task).Graph.Revision
		for _, node := range plan.AddNodes {
			out.Nodes = append(out.Nodes, node.ID)
		}
	}
	// Non-executing commands preserve the conflict park and reservation. Release or
	// quarantine is the effect-settlement owner, not a side effect of acknowledgment.
	if _, err := tx.ExecContext(ctx, "INSERT INTO flow_events(project,schema_version,entity_id,run_id,evidence) VALUES(?,1,?,?,?)", c.Project, c.Notification, c.AnalysisRun, canonicalJSON(c)); err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO flow_conflict_repairs(identity,project,task_id,digest,evidence) VALUES(?,?,?,?,?)", c.Notification, c.Project, c.Task, c.Digest[:], canonicalJSON(out))
	return out, err
}
