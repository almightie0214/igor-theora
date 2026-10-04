package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

type AgentRunID string
type OriginKind string

const (
	OriginWorkExecution OriginKind = "work_execution"
	OriginRoom          OriginKind = "room_request"
	MaxManifestBytes               = 4 * 1024 * 1024
)

// ExecutionOrigin is a tagged union. Room is reserved, never dispatched or admitted
// by this boundary. The caller authenticates Flow claims; storing one neither
// validates its current lease nor authorizes a provider or Tool dispatch.
type ExecutionOrigin struct {
	Kind          OriginKind
	WorkExecution *WorkExecutionRequest
	Room          *RoomRequestOrigin
}
type RoomRequestOrigin struct {
	RequestID       string
	TriggerSequence int64
	ScopeDigest     [32]byte
}

// BudgetLimit preserves explicit zero as distinct from unset, with provenance.
type BudgetLimit struct {
	Value     uint64
	Source    string
	Principal string
	Reason    string
}
type BudgetSnapshot struct {
	Allocation *budgetplan.Policy `json:",omitempty"`
	Supervisor json.RawMessage    `json:",omitempty"`
	Pricing    *PricingSnapshot
	// PreviousRun is an optional consistency hint; Studio derives accounting identity
	// from the immutable Flow origin. A new Flow BudgetReference approves changed
	// cumulative ceilings; it never erases consumption.
	PreviousRun     AgentRunID
	Source          string
	InputTokens     *BudgetLimit
	OutputTokens    *BudgetLimit
	ReasoningTokens *BudgetLimit
	CostMicros      *BudgetLimit
}

// ExecutionScope without a process profile permits no process execution. A
// selected profile requires a durable Project approval; it is still not spawn
// authority. The executor must recheck current approval and containment later.
type ExecutionScope struct {
	Workspace   string
	Scratch     string
	ScopeDigest [32]byte
	Profile     string
	Platform    string
	ApprovalID  string
}
type AdmissionCommand struct {
	recovery    *WorkRecoveryAdmission // Only Studio seals recovery accounting.
	fix         *FixAdmission          // Only AdmitFix seals assignment lineage.
	review      *ReviewerPacket        // Only AdmitReviewer may construct this binding.
	Lane        LaneRef
	Origin      ExecutionOrigin
	Crew        CrewMaterial
	Execution   ExecutionScope
	ContextView string
	Budget      BudgetSnapshot
	current     func(context.Context, *sql.Tx) error
}
type AdmissionSnapshot struct {
	PreservedSource       *PreservedSourceAdmission `json:",omitempty"`
	SessionPreparation    *WorkSessionPreparation   `json:",omitempty"`
	SessionSelection      SessionSelectionBinding
	Accounting            *WorkAccountingAdmission `json:",omitempty"`
	Session               string
	SessionSource         *SessionHead           `json:",omitempty"`
	SessionRecoveryReason string                 `json:",omitempty"`
	Recovery              *WorkRecoveryAdmission `json:",omitempty"`
	Fix                   *FixAdmission          `json:",omitempty"`
	Review                *ReviewerPacket        `json:",omitempty"`
	Lane                  LaneRef
	Origin                ExecutionOrigin
	Crew                  json.RawMessage
	CrewDigest            [32]byte
	Execution             ExecutionScope
	Approval              *ProcessApproval
	ContextView           string
	Budget                BudgetSnapshot
}
type SessionSelectionBinding struct {
	Command  string
	Revision uint64
}
type RunManifest struct {
	ID        AgentRunID
	Digest    [32]byte
	Admission AdmissionSnapshot
}

func admissionSnapshot(c AdmissionCommand) (AdmissionSnapshot, error) {
	a := AdmissionSnapshot{Recovery: c.recovery, Fix: c.fix, Review: c.review, Lane: c.Lane, Origin: c.Origin, Crew: json.RawMessage(c.Crew.content), CrewDigest: c.Crew.digest, Execution: c.Execution, ContextView: c.ContextView, Budget: c.Budget}
	if a.Origin.Kind != OriginWorkExecution || a.Origin.WorkExecution == nil || a.Origin.Room != nil {
		return a, errors.New("unsupported execution origin")
	}
	r := a.Origin.WorkExecution
	for _, key := range []string{string(r.Project), string(r.Goal), string(r.Task), r.RunID, r.ExecutorKey, c.ContextView, c.Execution.Workspace, c.Budget.Source} {
		if !validKey(key) {
			return a, errors.New("invalid admission identity")
		}
	}
	if string(r.Project) != c.Lane.Room.Project || c.Crew.project != r.Project {
		return a, errors.New("invalid admission scope")
	}
	if a.CrewDigest == ([32]byte{}) || c.Crew.agent != c.Lane.Agent || fmt.Sprintf("%x", c.Crew.contractDigest) != c.Lane.RoleRevision {
		return a, errors.New("Crew snapshot does not match Lane")
	}
	if c.Execution.ScopeDigest == ([32]byte{}) {
		return a, errors.New("execution scope digest required")
	}
	if err := validateBudget(c.Budget); err != nil {
		return a, err
	}
	if err := validateSubmissionRecoveryCrew(a); err != nil {
		return a, err
	}
	return a, validateTaskMaterial(r)
}
func validateBudget(b BudgetSnapshot) error {
	if err := validateSupervisorPolicy(b); err != nil {
		return err
	}
	if err := validatePricing(b.Pricing); err != nil {
		return err
	}
	for _, limit := range []*BudgetLimit{b.InputTokens, b.OutputTokens, b.ReasoningTokens, b.CostMicros} {
		if limit == nil {
			continue
		}
		if !validKey(limit.Source) || !validKey(limit.Principal) || !validKey(limit.Reason) {
			return errors.New("explicit budget requires provenance")
		}
	}
	return nil
}

// Admit stores detached, exact configuration bytes once per Project/WorkExecution.
// Claim takeover preserves admission and resolves its unique WorkExecution identity.
// No Flow store is read or written.
func (s *Store) Admit(ctx context.Context, c AdmissionCommand) (out RunManifest, err error) {
	if c.Origin.WorkExecution != nil && c.Origin.WorkExecution.recordedAuthority {
		return out, ErrConflict
	}
	if err := requireRecoveryAdmission(c); err != nil {
		return out, err
	}
	if err := requireFixAdmission(c); err != nil {
		return out, err
	}
	a, err := admissionSnapshot(c)
	if err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkLane(ctx, tx, c.Lane); e != nil {
			return e
		}
		approval, e := loadAdmissionApproval(ctx, tx, c.Lane.Room.Project, c.Execution)
		if e != nil {
			return e
		}
		if e = validateAgentDelegatedApproval(approval, a); e != nil {
			return e
		}
		if e = prepareAdmissionAccounting(ctx, tx, &a); e != nil {
			return fmt.Errorf("admission accounting: %w", e)
		}
		if e = prepareAdmissionSession(ctx, tx, &a); e != nil {
			return fmt.Errorf("admission Session: %w", e)
		}
		if e = prepareAdmissionPreservedSource(ctx, tx, &a); e != nil {
			return e
		}
		replayed, e := replayAdmission(ctx, tx, a, &out)
		if e != nil || replayed {
			return e
		}
		if c.current != nil {
			if e = c.current(ctx, tx); e != nil {
				return e
			}
		}
		a.Approval = approval
		return persistAdmission(ctx, tx, a, &out)
	})
	if err != nil {
		return RunManifest{}, err
	}
	return out, nil
}
func decodeManifest(id AgentRunID, data []byte, out *RunManifest) error {
	out.ID = id
	out.Digest = sha256.Sum256(data)
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&out.Admission); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return ErrConflict
	}
	return nil
}
func checkRun(ctx context.Context, tx *sql.Tx, lane LaneRef, run AgentRunID) error {
	if err := checkLane(ctx, tx, lane); err != nil {
		return err
	}
	var found string
	return tx.QueryRowContext(ctx, `SELECT run_id FROM studio_runs WHERE run_id=? AND lane=? AND project=?`, run, lane.ID, lane.Room.Project).Scan(&found)
}
func (s *Store) Manifest(ctx context.Context, lane LaneRef, id AgentRunID) (out RunManifest, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, lane, id); e != nil {
			return e
		}
		var data []byte
		if e := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, id).Scan(&data); e != nil {
			return e
		}
		return decodeManifest(id, data, &out)
	})
	if err != nil {
		return RunManifest{}, err
	}
	return out, nil
}

// persistAdmission publishes one immutable execution and its native bindings atomically.
func persistAdmission(ctx context.Context, tx *sql.Tx, a AdmissionSnapshot, out *RunManifest) error {
	data, e := json.Marshal(a)
	if e != nil {
		return e
	}
	if len(data) > MaxManifestBytes {
		return errors.New("manifest exceeds storage bound")
	}
	out.ID = AgentRunID(a.Origin.WorkExecution.RunID)
	_, e = tx.ExecContext(ctx, `INSERT INTO studio_runs(run_id,project,work_execution,lane,admission) VALUES(?,?,?,?,?)`, out.ID, a.Lane.Room.Project, a.Origin.WorkExecution.RunID, a.Lane.ID, data)
	if e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO studio_session_attempts VALUES(?,?)`, out.ID, a.Session); e != nil {
		return e
	}
	if e = persistExecutionBinding(ctx, tx, out.ID, a, data); e != nil {
		return e
	}
	return decodeManifest(out.ID, data, out)
}
