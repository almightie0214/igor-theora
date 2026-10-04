package flow

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
)

type ReplayClass string

const (
	ReplayUnknown        ReplayClass = "unknown"
	ReplaySideEffectFree ReplayClass = "side_effect_free"
)

// ReplayClass is trusted adapter evidence, never a graph author's assertion.
type ClaimCommand struct {
	Project     ProjectKey
	Goal        GoalID
	CommandID   string
	ReplayClass ReplayClass
	// Resources is resolved by trusted composition before claim, keyed by WorkUnit.
	Resources map[WorkID]ExecutionResources `json:",omitzero"`
}
type ExecutionRequest struct {
	StartCommit          string                  `json:",omitempty"`
	PreservedSource      *PreservedSourceBinding `json:",omitempty"`
	WorkflowRun          string
	SessionPurpose       string
	ContextSourceRun     string
	WorkspaceSourceRun   string
	AccountingSourceRun  string
	ContextKey           string
	SelectedSession      string
	SelectionRevision    uint64
	SelectionCommand     string
	SessionPreparation   string
	SessionHandoffDigest [32]byte
	ResumeExisting       bool `json:",omitempty"`
	Project              ProjectKey
	Goal                 GoalID
	Task                 TaskID
	WorkUnit             WorkID
	RunID                string
	Epoch                int64
	ClaimToken           string
	TaskGraph            GraphRevision
	ExecutorKey          string
	Inputs               map[string]ArtifactBinding
	Policy               RetryPolicy
	ScopeRevision        uint64 // Admission evidence fixed in the durable receipt, not reloaded on replay.
	ReplayClass          ReplayClass
	ReplacedRuns         []string             `json:",omitempty"` // Authenticated retry chain since the last park, oldest first.
	ContinuationRun      string               `json:",omitempty"` // Authenticated parked Run, distinct from Artifact lineage.
	FreshRecovery        *WorkRecoveryBinding `json:",omitempty"` // Flow-issued fresh work/accounting lineage.
	Checkpoint           []byte
	RemainingWork        string
	BudgetReference      string
	Resources            ExecutionResources `json:",omitempty"`
	Integration          *IntegrationEntry  `json:",omitempty"`
	Handoff              *ExecutionHandoff  `json:",omitempty"`
}

// ExecutionHandoff is Flow-owned admission evidence for the one deterministic
// finalizer allowed to inherit a model Run's protected workspace.
type ExecutionHandoff struct {
	SourceRun        string
	SubmissionDigest [32]byte
	Resources        ExecutionResources
}

// Replayed receipts convey no new dispatch authority. Neither a fresh claim nor
// this flag promises exactly-once external effects.
type ClaimReceipt struct {
	Request  *ExecutionRequest
	Reason   string
	Replayed bool
}

func (r Root) Claim(ctx context.Context, c ClaimCommand) (ClaimReceipt, error) {
	var receipt ClaimReceipt
	if r.store == nil {
		return receipt, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return receipt, err
	}
	if blank(c.Goal) || !utf8.ValidString(string(c.Goal)) {
		return receipt, invalid(InvalidScope, "goal", "required UTF-8 identity")
	}
	if c.ReplayClass == "" {
		c.ReplayClass = ReplayUnknown
	}
	if c.ReplayClass != ReplayUnknown && c.ReplayClass != ReplaySideEffectFree {
		return receipt, invalid(InvalidPolicy, "replay_class", "unknown class")
	}
	// Digest the original command so a receipt can replay without re-resolving
	// filesystem paths after restart or later workspace changes.
	digest := commandDigest("claim", c)
	// Filesystem resolution can block; do not prevent existing claim renewals
	// while preparing a sibling's physical scope. Authority is checked below.
	scopes, scopeErr := normalizeExecutionResources(c.Resources)
	return r.claimPrepared(ctx, c, digest, scopeErr, func(tx *sql.Tx, rt *runtimeState) (ExecutionRequest, string, error) {
		return prepareClaim(ctx, tx, c, scopes, rt)
	})
}

// Both Goal and Project admission persist through this single receipt/Run/slot
// transaction. Candidate selection is never authority outside that transaction.
func (r Root) claimPrepared(ctx context.Context, c ClaimCommand, digest [32]byte, scopeErr error, prepare func(*sql.Tx, *runtimeState) (ExecutionRequest, string, error)) (ClaimReceipt, error) {
	var receipt ClaimReceipt
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	var deadline time.Time
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &receipt)
		if err != nil {
			return err
		}
		if found {
			receipt.Replayed = true
			return nil
		}
		rt := &r.store.runtime
		if rt.epoch == 0 {
			return ErrRuntimeUnavailable
		}
		if scopeErr != nil {
			return scopeErr
		}
		request, reason, err := prepare(tx, rt)
		if err != nil {
			return err
		}
		if reason != "" {
			receipt.Reason = reason
			return persistCommand(ctx, tx, c.Project, c.CommandID, string(c.Goal), "", digest, receipt)
		}
		if !request.ResumeExisting {
			if err = loadContinuation(ctx, tx, &request); err != nil {
				return err
			}
		}
		now := rt.policy.Now()
		if err := persistClaim(ctx, tx, &request, rt.policy, now); err != nil {
			return err
		}
		receipt.Request = &request
		deadline = now.Add(rt.policy.LeaseDuration)
		return persistCommand(ctx, tx, c.Project, c.CommandID, request.RunID, request.RunID, digest, receipt)
	})
	if err != nil {
		return ClaimReceipt{}, err
	}
	if !deadline.IsZero() {
		r.store.writer.Lock()
		r.store.runtime.deadlines[receipt.Request.RunID] = deadline
		r.store.writer.Unlock()
	}
	return receipt, nil
}
func validateCommandIdentity(p ProjectKey, id string) error {
	if blank(p) || blank(id) || !utf8.ValidString(string(p)) || !utf8.ValidString(id) {
		return invalid(InvalidScope, "command", "project and command require UTF-8 identity")
	}
	return nil
}
func commandDigest(kind string, payload any) [32]byte {
	return sha256.Sum256(canonicalJSON(struct {
		Kind    string
		Payload any
	}{kind, payload}))
}
func loadCommandReceipt(ctx context.Context, tx *sql.Tx, p ProjectKey, id string, digest [32]byte, out any) (bool, error) {
	var stored, data []byte
	err := tx.QueryRowContext(ctx, "SELECT payload_digest,result_identity FROM flow_receipts WHERE project=? AND command_id=?", p, id).Scan(&stored, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !equalDigest(stored, digest) {
		return false, ErrIdempotencyConflict
	}
	return true, json.Unmarshal(data, out)
}
func persistCommand(ctx context.Context, tx *sql.Tx, p ProjectKey, id, entity, run string, digest [32]byte, receipt any) error {
	data := canonicalJSON(receipt)
	var runRef any
	if run != "" {
		runRef = run
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO flow_events(project,entity_id,command_id,run_id,evidence) VALUES(?,?,?,?,?)", p, entity, id, runRef, data); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO flow_receipts VALUES(?,?,?,?)", p, id, digest[:], data)
	return err
}
func newExecutionRequest(b GoalBundle, d WorkDecision, epoch int64, replay ReplayClass) (ExecutionRequest, error) {
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return ExecutionRequest{}, err
	}
	for _, t := range b.Tasks {
		if t.ID != d.Task {
			continue
		}
		for _, n := range t.Workflow.Units {
			if n.ID == d.WorkUnit {
				return ExecutionRequest{Project: b.Project, Goal: b.ID, Task: t.ID, WorkUnit: n.ID, RunID: hex.EncodeToString(entropy[:16]), ClaimToken: hex.EncodeToString(entropy[16:]), Epoch: epoch, TaskGraph: b.Graph, WorkflowRun: t.Workflow.WorkflowRun, ExecutorKey: n.ExecutorKey, Inputs: d.Inputs, Policy: *n.Policy, ReplayClass: replay}, nil
			}
		}
	}
	return ExecutionRequest{}, &IntegrityError{d.WorkUnit, "ready definition missing"}
}
