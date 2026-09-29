package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
)

var ErrUnsupportedResult = errors.New("unsupported_result_class")
var ErrInvalidResult = errors.New("invalid_result")

type ArtifactOutput struct {
	Port string
	Type string

	Payload []byte
	Digest  [32]byte
	Sources []string
}

// WorkStop is a settled worker report, not a successful Artifact or authority
// to resume. MissingPrerequisite retains the existing domain-specific evidence.
type WorkStop struct {
	Reason              string
	Completed           []string
	Remaining           []string
	Evidence            []string
	ResumeCondition     string
	NextAction          string
	MissingPrerequisite *MissingPrerequisite `json:",omitempty"`
}

// SettleCommand carries normalized trusted executor evidence. The Flow boundary
// computes the versioned canonical digest rather than trusting caller encoding.
type SettleCommand struct {
	FindingsResolved  *FindingsResolution           `json:",omitempty"`
	Completion        *CompletionEvidence           `json:",omitempty"`
	Prerequisite      *MissingPrerequisite          `json:",omitempty"`
	Stop              *WorkStop                     `json:",omitempty"`
	workContinuation  bool                          // Set only by Flow after validating its supervisory ledger.
	ReviewIntegration *IntegrationCandidateEvidence `json:",omitempty"`
	TokenAssessment   string                        `json:",omitempty"`
	Project           ProjectKey
	CommandID         string
	RunID             string
	AgentRun          string   `json:",omitempty"`
	AssignedAgent     string   `json:",omitempty"`
	CrewRevision      uint64   `json:",omitempty"`
	CrewDigest        [32]byte `json:",omitzero"`
	ManifestDigest    [32]byte `json:",omitzero"`
	Epoch             int64
	ClaimToken        string
	ResultID          string
	Class             string
	Reason            string
	Outcome           string
	EffectState       string
	ReplayClass       ReplayClass
	Outputs           []ArtifactOutput
	Checkpoint        []byte
	RemainingWork     string
	BudgetEvidence    string
	Calls             []ExecutionCallObservation `json:",omitempty"`
}
type SettleReceipt struct {
	Completion *CompletionCheckpoint        `json:",omitempty"`
	Readiness  *IntegrationReadinessReceipt `json:",omitempty"`
	RunID      string
	ResultID   string
	Artifacts  map[string]ArtifactBinding
	Expansion  *DevelopmentExpansionPlan `json:",omitempty"`
}

type ExecutionObservationReceipt struct {
	Project      ProjectKey
	RunID        string
	ResultID     string
	ResultDigest [32]byte
	Resources    ExecutionResources
	Operations   []ExecutionOperation
	Calls        []ExecutionCallObservation
}

type ExecutionCallObservation struct {
	AgentRun, Invocation, Dispatch  string
	Provider, Group, Account, Model string
	Purpose, State, Reference       string
	EvidenceDigest                  [32]byte
}

func canonicalResult(c SettleCommand) SettleCommand {
	c.CommandID = ""
	c.Calls = nil // Studio evidence advances independently of the immutable business result.
	if c.Stop != nil {
		stop := *c.Stop
		stop.Completed = slices.Clone(stop.Completed)
		stop.Remaining = slices.Clone(stop.Remaining)
		stop.Evidence = slices.Clone(stop.Evidence)
		if stop.MissingPrerequisite != nil {
			prerequisite := *stop.MissingPrerequisite
			stop.MissingPrerequisite = &prerequisite
		}
		c.Stop = &stop
	}
	c.Outputs = append([]ArtifactOutput{}, c.Outputs...)
	for i := range c.Outputs {
		c.Outputs[i].Sources = append([]string{}, c.Outputs[i].Sources...)
		sort.Strings(c.Outputs[i].Sources)
	}
	sort.Slice(c.Outputs, func(i, j int) bool { return c.Outputs[i].Port < c.Outputs[j].Port })
	return c
}
func (r Root) Settle(ctx context.Context, c SettleCommand) (SettleReceipt, error) {
	return r.settle(ctx, c, nil, nil)
}

type developmentExpansionPlanner func(context.Context, *sql.Tx, SettleCommand) (*DevelopmentExpansionApplication, error)

func (r Root) settle(ctx context.Context, c SettleCommand, expansion *DevelopmentExpansionApplication, planner developmentExpansionPlanner) (SettleReceipt, error) {
	if _, err := r.ObserveExecution(ctx, c); err != nil {
		return SettleReceipt{}, err
	}
	return r.acceptExecution(ctx, c, expansion, planner)
}

// ObserveExecution durably ends execution occupancy before Flow evaluates the
// executor's business output. The immutable result digest fences every replay.
func (r Root) ObserveExecution(ctx context.Context, c SettleCommand) (ExecutionObservationReceipt, error) {
	var receipt ExecutionObservationReceipt
	if r.store == nil {
		return receipt, ErrRuntimeUnavailable
	}
	if err := validateResultUTF8(c); err != nil {
		return receipt, err
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return receipt, err
	}
	if err := validateResultIdentity(c); err != nil {
		return receipt, err
	}
	digest := commandDigest("result", canonicalResult(c))
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadExecutionObservation(ctx, tx, c, digest, &receipt)
		if err != nil || found {
			return err
		}
		if _, _, err = r.store.settlementRun(ctx, tx, c); err != nil {
			return err
		}
		var resources []byte
		if err = tx.QueryRowContext(ctx, `SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?`, c.Project, c.RunID).Scan(&resources); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE flow_runs SET state='observed' WHERE project=? AND id=? AND state='running' AND epoch=? AND claim_token=?`, c.Project, c.RunID, c.Epoch, c.ClaimToken); err != nil {
			return err
		}
		if err = observeExecutionOccupancy(ctx, tx, c); err != nil {
			return err
		}
		receipt = ExecutionObservationReceipt{Project: c.Project, RunID: c.RunID, ResultID: c.ResultID, ResultDigest: digest}
		if err = json.Unmarshal(resources, &receipt.Resources); err != nil {
			return err
		}
		if receipt.Operations, err = executionOperationEvidence(ctx, tx, c.Project, c.RunID); err != nil {
			return err
		}
		receipt.Calls = append([]ExecutionCallObservation(nil), c.Calls...)
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_execution_observations VALUES(?,?,?,?,?,?)`, c.Project, c.RunID, c.ResultID, digest[:], canonicalJSON(canonicalResult(c)), canonicalJSON(receipt))
		return err
	})
	if err != nil {
		return ExecutionObservationReceipt{}, err
	}
	r.store.writer.Lock()
	delete(r.store.runtime.deadlines, c.RunID)
	r.store.writer.Unlock()
	return receipt, nil
}

func executionObservedResources(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) (ExecutionResources, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?`, project, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT receipt FROM flow_execution_observations WHERE project=? AND run_id=?`, project, run).Scan(&raw)
		if err != nil {
			return ExecutionResources{}, err
		}
		var receipt ExecutionObservationReceipt
		if json.Unmarshal(raw, &receipt) != nil {
			return ExecutionResources{}, ErrInvalidResult
		}
		return receipt.Resources, nil
	}
	if err != nil {
		return ExecutionResources{}, err
	}
	var resources ExecutionResources
	if json.Unmarshal(raw, &resources) != nil {
		return ExecutionResources{}, ErrInvalidResult
	}
	return resources, nil
}

func loadExecutionObservation(ctx context.Context, tx *sql.Tx, c SettleCommand, digest [32]byte, out *ExecutionObservationReceipt) (bool, error) {
	var stored, data []byte
	var resultID string
	err := tx.QueryRowContext(ctx, `SELECT result_id,result_digest,receipt FROM flow_execution_observations WHERE project=? AND run_id=?`, c.Project, c.RunID).Scan(&resultID, &stored, &data)
	if errors.Is(err, sql.ErrNoRows) {
		var conflict int
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_execution_observations WHERE run_id=? OR project=? AND result_id=?)`, c.RunID, c.Project, c.ResultID).Scan(&conflict)
		if err != nil || conflict == 0 {
			return false, err
		}
		return false, ErrIdempotencyConflict
	}
	if err != nil {
		return false, err
	}
	if resultID != c.ResultID || !equalDigest(stored, digest) {
		return false, ErrIdempotencyConflict
	}
	return true, json.Unmarshal(data, out)
}

func observeExecutionOccupancy(ctx context.Context, tx *sql.Tx, c SettleCommand) error {
	var unresolved int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled')`, c.Project, c.RunID).Scan(&unresolved); err != nil {
		return err
	}
	if c.EffectState == "unknown" || unresolved != 0 {
		_, err := tx.ExecContext(ctx, `UPDATE flow_claims SET state='quarantined' WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='active'`, c.Project, c.RunID, c.Epoch, c.ClaimToken)
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM flow_claims WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='active'`, c.Project, c.RunID, c.Epoch, c.ClaimToken)
	return err
}

func executionOperationEvidence(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) ([]ExecutionOperation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT operation_id,effect_key,state FROM flow_execution_operations WHERE project=? AND run_id=? ORDER BY operation_id`, project, run)
	if err != nil {
		return nil, err
	}
	var operations []ExecutionOperation
	for rows.Next() {
		var operation ExecutionOperation
		if err = rows.Scan(&operation.ID, &operation.Key, &operation.State); err != nil {
			rows.Close()
			return nil, err
		}
		operations = append(operations, operation)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	return operations, nil
}

func validateExecutionObservationEvidence(ctx context.Context, tx *sql.Tx, receipt ExecutionObservationReceipt, current []ExecutionCallObservation) error {
	operations, err := executionOperationEvidence(ctx, tx, receipt.Project, receipt.RunID)
	if err != nil || len(operations) != len(receipt.Operations) || len(current) != len(receipt.Calls) {
		if err != nil {
			return err
		}
		return ErrInvalidResult
	}
	for i, observed := range receipt.Operations {
		current := operations[i]
		if current.ID != observed.ID || current.Key != observed.Key || !monotoneEvidenceState(observed.State, current.State) {
			return ErrInvalidResult
		}
	}
	for i, observed := range receipt.Calls {
		now := current[i]
		if callObservationIdentity(observed) != callObservationIdentity(now) || !monotoneCallState(observed.State, now.State) || now.EvidenceDigest == [32]byte{} {
			return ErrInvalidResult
		}
	}
	return nil
}

func callObservationIdentity(c ExecutionCallObservation) string {
	return c.AgentRun + "\x00" + c.Invocation + "\x00" + c.Dispatch + "\x00" + c.Provider + "\x00" + c.Group + "\x00" + c.Account + "\x00" + c.Model + "\x00" + c.Purpose
}

func monotoneCallState(before, after string) bool {
	return before == after || before == "effect_unknown" && (after == "terminated" || after == "not_dispatched")
}

func monotoneEvidenceState(before, after string) bool {
	if before == after || before == "active" && (after == "unknown" || after == "quarantined" || after == "settled" || after == "released") {
		return true
	}
	return (before == "unknown" || before == "quarantined") && (after == "settled" || after == "released")
}

func (r Root) AcceptExecution(ctx context.Context, c SettleCommand) (SettleReceipt, error) {
	return r.acceptExecution(ctx, c, nil, r.planAcceptedDevelopment)
}

func (r Root) acceptExecution(ctx context.Context, c SettleCommand, expansion *DevelopmentExpansionApplication, planner developmentExpansionPlanner) (SettleReceipt, error) {
	var receipt SettleReceipt
	if r.store == nil {
		return receipt, ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	if err := validateResultUTF8(c); err != nil {
		return receipt, err
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return receipt, err
	}
	if err := validateResultIdentity(c); err != nil {
		return receipt, err
	}
	digest := commandDigest("result", canonicalResult(c))
	var decision failureDecision
	err := r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := replaySettlement(ctx, tx, c, digest, &receipt)
		if err != nil || found {
			return err
		}
		var observation ExecutionObservationReceipt
		found, err = loadExecutionObservation(ctx, tx, c, digest, &observation)
		if err != nil {
			return err
		}
		if !found {
			return ErrStaleRun
		}
		if err = validateExecutionObservationEvidence(ctx, tx, observation, c.Calls); err != nil {
			return err
		}
		planned := expansion
		if planner != nil {
			planned, err = planner(ctx, tx, c)
			if err != nil {
				return err
			}
		}
		receipt, decision, err = r.store.settleFreshResult(ctx, tx, c, planned, digest)
		return err
	})
	if err != nil {
		return SettleReceipt{}, err
	}
	r.store.writer.Lock()
	delete(r.store.runtime.deadlines, c.RunID)
	if decision.Delay > 0 {
		r.store.runtime.retries[c.RunID] = r.store.runtime.policy.Now().Add(decision.Delay)
	}
	r.store.writer.Unlock()
	return receipt, nil
}
func replaySettlement(ctx context.Context, tx *sql.Tx, c SettleCommand, digest [32]byte, out *SettleReceipt) (bool, error) {
	found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, out)
	if err != nil || found {
		return found, err
	}
	found, err = acceptedResult(ctx, tx, c, digest, out)
	if err != nil || !found {
		return found, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO flow_receipts VALUES(?,?,?,?)", c.Project, c.CommandID, digest[:], canonicalJSON(out))
	return true, err
}

func acceptedResult(ctx context.Context, tx *sql.Tx, c SettleCommand, digest [32]byte, out *SettleReceipt) (bool, error) {
	var stored, data []byte
	var run string
	err := tx.QueryRowContext(ctx, "SELECT id,result_digest,result FROM flow_runs WHERE project=? AND result_id=?", c.Project, c.ResultID).Scan(&run, &stored, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if run != c.RunID || !equalDigest(stored, digest) {
		return false, ErrIdempotencyConflict
	}
	// The original command receipt is durable even after another runtime starts.
	var original SettleCommand
	if err = json.Unmarshal(data, &original); err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, "SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND command_id=?", c.Project, c.RunID, original.CommandID).Scan(&data)
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(data, out)
}
