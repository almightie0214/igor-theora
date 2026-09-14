package flow

import (
	"context"
	"database/sql"
	"encoding/hex"
	"strings"
)

// ConflictReference addresses immutable Studio evidence. Flow never opens Git
// objects or writes Maestro's store; trusted composition authenticates the receipt.
type ConflictReference struct {
	Object string
	Digest [32]byte
}

// IntegrationConflictEvidence is normalized from retained executor evidence, not
// model output. Effect describes that retained observation; EffectState on the
// notification separately records Flow's settlement (ack cannot reconcile it).
type IntegrationConflictEvidence struct {
	PreparationRun                                   string
	IntegrationBranchRef, Head, ImplementationCommit string
	MergeBases                                       []string
	Strategy, Effect                                 string
	Reference                                        ConflictReference
}

type IntegrationConflictNotification struct {
	Identity                             string
	Project                              ProjectKey
	Goal                                 GoalID
	Task                                 TaskID
	Node                                 NodeID
	RunID, ResultID                      string
	Revision                             GraphRevision
	Reservation, IntegrationGitTargetKey string
	Evidence                             IntegrationConflictEvidence
	EffectState                          string
	Receipt                              *IntegrationConflictReceipt `json:",omitempty"`
}

// Decode before any write, including the unknown-effect path where ordinary
// success Artifact validation is intentionally not used.
func prepareIntegrationConflict(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand, capacity int) (*IntegrationConflictNotification, error) {
	if c.Outcome != string(DevelopmentConflict) {
		return nil, nil
	}
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal}, capacity)
	if err != nil {
		return nil, err
	}
	task := lineageTask(snapshot.Bundle, q.Task)
	binding, ok := developmentBinding(task.Graph, q.Node)
	// Outcome names are local to each Node contract. An ordinary Node's
	// "conflict" must still use normal success or unknown-effect settlement.
	if !ok {
		return nil, nil
	}
	if binding.Retired || binding.Stage != DevelopmentPrepare {
		return nil, ErrInvalidResult
	}
	// Target-less development templates predate integration admission and cannot
	// publish. Keep their existing semantic park; only target-managed paths enter
	// this outbox and require the normalized conflict contract.
	if task.Graph.Development.IntegrationGitTargetKey == "" {
		return nil, nil
	}
	if c.Class != "success" && c.Class != "effect_unknown" {
		return nil, ErrInvalidResult
	}
	e, err := decodeConflictArtifact(q, c)
	if err != nil {
		return nil, err
	}
	entry, allowed, err := integrationClaimEntry(ctx, tx, task, q.Project, q.Node)
	if err != nil {
		return nil, err
	}
	if !allowed || entry == nil || !entry.Reserved {
		return nil, ErrStaleRun
	}
	digest := commandDigest("integration_conflict", []string{string(q.Project), q.RunID, c.ResultID})
	return &IntegrationConflictNotification{Identity: hex.EncodeToString(digest[:]), Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, ResultID: c.ResultID, Revision: q.ExecutionGraph, Reservation: entry.Identity, IntegrationGitTargetKey: entry.IntegrationGitTargetKey, Evidence: e, EffectState: c.EffectState}, nil
}

func decodeConflictArtifact(q ExecutionRequest, c SettleCommand) (IntegrationConflictEvidence, error) {
	var empty IntegrationConflictEvidence
	contract, _ := DevelopmentContract(DevelopmentPrepare)
	if len(c.Outputs) != 1 {
		return empty, ErrInvalidResult
	}
	if err := validateArtifact(c.Outputs[0], contract.Outputs[0]); err != nil {
		return empty, err
	}
	if c.Outputs[0].Port != contract.Outputs[0].Name {
		return empty, ErrInvalidResult
	}
	var payload struct {
		Candidate        any
		Conflict         *ConflictReference
		ConflictEvidence *IntegrationConflictEvidence
	}
	if err := decodeReviewJSON(c.Outputs[0].Payload, &payload); err != nil {
		return empty, err
	}
	if payload.Candidate != nil || payload.Conflict == nil || payload.ConflictEvidence == nil {
		return empty, ErrInvalidResult
	}
	e := *payload.ConflictEvidence
	if e.Reference != *payload.Conflict || e.PreparationRun != q.RunID || !validConflictEvidence(e) {
		return empty, ErrInvalidResult
	}
	if err := validateConflictSources(q, c.Outputs[0].Sources); err != nil {
		return empty, err
	}
	return e, nil
}

func validateConflictSources(q ExecutionRequest, sources []string) error {
	for _, name := range []string{"implementation", "target"} {
		input, ok := q.Inputs[name]
		if !ok || !containsConflictSource(sources, input.ID) {
			return ErrInvalidResult
		}
	}
	return nil
}

func containsConflictSource(sources []string, id string) bool {
	for _, source := range sources {
		if source == id && id != "" {
			return true
		}
	}
	return false
}

func validConflictEvidence(e IntegrationConflictEvidence) bool {
	if !reviewObjectID(e.Head) || !reviewObjectID(e.ImplementationCommit) || len(e.MergeBases) == 0 || e.Reference.Digest == ([32]byte{}) {
		return false
	}
	for _, base := range e.MergeBases {
		if !reviewObjectID(base) {
			return false
		}
	}
	for _, text := range []string{e.Strategy, e.Reference.Object, e.IntegrationBranchRef} {
		if !validIntegrationKey(text) {
			return false
		}
	}
	return strings.HasPrefix(e.IntegrationBranchRef, "refs/heads/") && (e.Effect == "quarantined" || e.Effect == "unknown" || e.Effect == "settled")
}

func persistIntegrationConflict(ctx context.Context, tx *sql.Tx, n *IntegrationConflictNotification, next *GoalBundle) error {
	if n == nil {
		return nil
	}
	if next != nil {
		n.Revision = lineageTask(*next, n.Task).Graph.Revision
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO flow_events(project,schema_version,entity_id,run_id,evidence) VALUES(?,1,?,?,?)", n.Project, n.Identity, n.RunID, canonicalJSON(n))
	if err != nil {
		return err
	}
	sequence, err := result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO flow_integration_conflicts(identity,project,run_id,result_id,sequence,evidence) VALUES(?,?,?,?,?,?)", n.Identity, n.Project, n.RunID, n.ResultID, sequence, canonicalJSON(n))
	return err
}
