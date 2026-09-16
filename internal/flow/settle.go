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
	Prerequisite      *MissingPrerequisite          `json:",omitempty"`
	Stop              *WorkStop                     `json:",omitempty"`
	workContinuation  bool                          // Set only by Flow after validating its supervisory ledger.
	ReviewIntegration *IntegrationCandidateEvidence `json:",omitempty"`
	TokenAssessment   string                        `json:",omitempty"`
	Project           ProjectKey
	CommandID         string
	RunID             string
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
}
type SettleReceipt struct {
	Readiness *IntegrationReadinessReceipt `json:",omitempty"`
	RunID     string
	ResultID  string
	Artifacts map[string]ArtifactBinding
	Expansion *DevelopmentExpansionPlan `json:",omitempty"`
}

func canonicalResult(c SettleCommand) SettleCommand {
	c.CommandID = ""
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
