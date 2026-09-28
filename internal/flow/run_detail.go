package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// RunDetail is exact historical evidence, not the current node's result. Raw
// settlement/claim documents contain authority and must never cross the API.
type RunDetail struct {
	RemainingWork                         string
	Reason                                string
	Stop                                  *WorkStop           `json:",omitempty"`
	GateReport                            *ReviewGateEvidence `json:",omitempty"`
	Project                               ProjectKey
	Goal                                  GoalID
	Run                                   RunHistory
	Stage                                 DevelopmentStage
	Round                                 uint32
	AttemptReference                      string
	AttemptState                          string
	Executor                              string
	ResultID, Class, Outcome, EffectState string
	Artifacts                             []RunArtifactDetail
	Operations                            []OperationProtection
}

// OperationProtection is deliberately detached from physical keys and claim
// material. It explains retained protection without granting recovery authority.
type OperationProtection struct {
	ID, Kind, State, Resource, Evidence, OwnerState, RequiredConfirmation string
	Run, AttemptReference, AttemptState                                   string
	Round                                                                 uint32
	Ordinal                                                               int
	AllowedActions                                                        []string
}

type RunArtifactDetail struct {
	Binding  ArtifactBinding
	Digest   [32]byte
	Sources  []string
	Evidence any
}

type TaskLineageNodeRun struct {
	Run   string
	Node  NodeID
	Graph GraphRevision
}

// TaskLineageReceipt is the Flow-owned Task execution lineage. Graph reports
// current stage state; AllowedNodeRuns keeps each immutable Run binding.
type TaskLineageReceipt struct {
	Project         ProjectKey
	Goal            GoalID
	Task            TaskID
	Graph           GraphRevision
	AllowedNodeRuns []TaskLineageNodeRun
	HighWater       int64
	Revision        [32]byte
}

func (r Root) QueryTaskLineage(ctx context.Context, project ProjectKey, goal GoalID, task TaskID) (out TaskLineageReceipt, err error) {
	out.Project, out.Goal, out.Task, out.AllowedNodeRuns = project, goal, task, []TaskLineageNodeRun{}
	_, err = r.queryRuntime(ctx, project, goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		for _, current := range runtime.Snapshot.Bundle.Tasks {
			if current.ID == task {
				out.Graph = current.Graph.Revision
				break
			}
		}
		if out.Graph.ID == "" {
			return ErrNotFound
		}
		rows, e := tx.QueryContext(ctx, `SELECT r.id,r.node_id,r.graph_id,r.graph_revision FROM flow_runs r
 JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 WHERE r.project=? AND g.goal_id=? AND g.task_id=? AND g.kind='execution' AND r.graph_id=?
 ORDER BY r.graph_revision,r.node_id,r.ordinal,r.id`, project, goal, task, out.Graph.ID)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var run TaskLineageNodeRun
			if e = rows.Scan(&run.Run, &run.Node, &run.Graph.ID, &run.Graph.Revision); e != nil {
				return e
			}
			out.AllowedNodeRuns = append(out.AllowedNodeRuns, run)
		}
		if e = rows.Err(); e != nil {
			return e
		}
		return tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(sequence),0) FROM flow_events WHERE project=?", project).Scan(&out.HighWater)
	})
	if err != nil {
		return TaskLineageReceipt{}, err
	}
	out.Revision = sha256.Sum256(canonicalJSON(struct {
		Project         ProjectKey
		Goal            GoalID
		Task            TaskID
		AllowedNodeRuns []TaskLineageNodeRun
	}{out.Project, out.Goal, out.Task, out.AllowedNodeRuns}))
	return out, nil
}

func (r Root) QueryRunDetail(ctx context.Context, project ProjectKey, goal GoalID, run string) (out RunDetail, err error) {
	out.Project, out.Goal = project, goal
	_, err = r.queryRuntime(ctx, project, goal, func(tx *sql.Tx, runtime RuntimeQuery) error {
		var definition, result []byte
		err := tx.QueryRowContext(ctx, `SELECT r.id,g.task_id,r.node_id,r.graph_id,r.graph_revision,r.ordinal,r.state,COALESCE(s.state,''),g.definition,r.result
 FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 LEFT JOIN flow_claims s ON s.project=r.project AND s.run_id=r.id
 WHERE r.project=? AND g.goal_id=? AND r.id=?`, project, goal, run).Scan(&out.Run.Run, &out.Run.Task, &out.Run.Node, &out.Run.Graph, &out.Run.Revision, &out.Run.Ordinal, &out.Run.State, &out.Run.SlotState, &definition, &result)
		if err != nil {
			return err
		}
		var graph ExecutionGraph
		if err = json.Unmarshal(definition, &graph); err != nil {
			return err
		}
		for _, node := range graph.Nodes {
			if node.ID == out.Run.Node {
				out.Executor = node.ExecutorKey
				out.Run.Stage = string(node.Key)
			}
		}
		if binding, ok := developmentBinding(graph, out.Run.Node); ok {
			out.Stage, out.Round = binding.Stage, binding.Round
			out.Run.Stage = string(binding.Stage)
		}
		if len(result) > 0 {
			var settled settledRunResult
			if err = json.Unmarshal(result, &settled); err != nil {
				return err
			}
			out.ResultID, out.Class, out.Outcome, out.EffectState = settled.ResultID, settled.Class, settled.Outcome, settled.EffectState
			out.RemainingWork = settled.RemainingWork
			out.Reason = settled.Reason
			out.Stop = settled.Stop
			out.Run.Result = &RunResultObservation{settled.Class, settled.Outcome, settled.EffectState, settled.Reason, settled.DecisionReason}
			out.GateReport = parkedGateReport(out.Stage, settled.SettleCommand)
		}
		if out.Stage == DevelopmentGate && out.GateReport == nil {
			if err = readRecoveredGateReport(ctx, tx, project, run, &out); err != nil {
				return err
			}
		}
		if out.Operations, err = queryOperationProtections(ctx, tx, project, run); err != nil {
			return err
		}
		if err = readRunDetailArtifacts(ctx, tx, project, run, &out); err != nil {
			return err
		}
		projected := []RunHistory{out.Run}
		if err = projectWorkflowAttempts(ctx, tx, project, goal, runtime, projected); err != nil {
			return err
		}
		out.Run = projected[0]
		out.Round, out.AttemptReference, out.AttemptState = out.Run.Round, out.Run.AttemptReference, out.Run.AttemptState
		projectOperationAttempts(out.Operations, out.Run)
		return nil
	})
	if err != nil {
		return RunDetail{}, err
	}
	return out, nil
}

func queryOperationProtections(ctx context.Context, tx *sql.Tx, project ProjectKey, run string) ([]OperationProtection, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.run_id,o.operation_id,o.effect_key,o.state,
	 COALESCE(r.state='running' AND s.state='active' AND s.epoch=(SELECT max(epoch) FROM flow_epochs) AND s.epoch=r.epoch AND s.claim_token=r.claim_token,0)
 FROM flow_execution_operations o JOIN flow_runs r ON r.project=o.project AND r.id=o.run_id
 LEFT JOIN flow_claims s ON s.project=o.project AND s.run_id=o.run_id
 WHERE o.project=? AND o.run_id=? AND o.state!='settled' ORDER BY o.operation_id`, project, run)
	if err != nil {
		return nil, err
	}
	byRun, err := scanOperationProtections(rows, project)
	return byRun[run], err
}

func queryGoalOperationProtections(ctx context.Context, tx *sql.Tx, project ProjectKey, goal GoalID) (map[string][]OperationProtection, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.run_id,o.operation_id,o.effect_key,o.state,
	 COALESCE(r.state='running' AND s.state='active' AND s.epoch=(SELECT max(epoch) FROM flow_epochs) AND s.epoch=r.epoch AND s.claim_token=r.claim_token,0)
 FROM flow_execution_operations o JOIN flow_runs r ON r.project=o.project AND r.id=o.run_id
 JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 LEFT JOIN flow_claims s ON s.project=o.project AND s.run_id=o.run_id
 WHERE o.project=? AND g.goal_id=? AND o.state!='settled' ORDER BY o.run_id,o.operation_id`, project, goal)
	if err != nil {
		return nil, err
	}
	return scanOperationProtections(rows, project)
}

func scanOperationProtections(rows *sql.Rows, project ProjectKey) (map[string][]OperationProtection, error) {
	defer rows.Close()
	out := make(map[string][]OperationProtection)
	for rows.Next() {
		var run, id, key, state string
		var currentOwner bool
		if err := rows.Scan(&run, &id, &key, &state, &currentOwner); err != nil {
			return nil, err
		}
		out[run] = append(out[run], operationProtection(project, run, id, key, state, currentOwner))
	}
	return out, rows.Err()
}

func operationProtection(project ProjectKey, run, id, key, state string, currentOwner bool) OperationProtection {
	kind := id
	if prefix, _, ok := strings.Cut(id, "-"); ok {
		kind = prefix
	}
	resourceDigest := sha256.Sum256([]byte(key))
	evidenceDigest := sha256.Sum256([]byte(string(project) + "\x00" + run + "\x00" + id))
	owner := "retained"
	if currentOwner {
		owner = "active_execution"
	}
	required := "none"
	allowed := []string{"read_preserved_evidence"}
	if state != "settled" {
		required = "exact_owner_receipt"
		allowed = append(allowed, "run_non_conflicting_work")
	}
	return OperationProtection{ID: id, Kind: kind, State: state, Resource: fmt.Sprintf("resource:%x", resourceDigest[:8]), Evidence: fmt.Sprintf("operation:%x", evidenceDigest[:8]), OwnerState: owner, RequiredConfirmation: required, AllowedActions: allowed}
}

func readRunDetailArtifacts(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, out *RunDetail) error {
	bindings, err := readRunArtifacts(ctx, tx, project, run)
	if err != nil {
		return err
	}
	out.Artifacts = []RunArtifactDetail{}
	ports := make([]string, 0, len(bindings))
	for port := range bindings {
		ports = append(ports, port)
	}
	sort.Strings(ports)
	for _, port := range ports {
		binding := bindings[port]
		artifact, err := readClaimArtifact(ctx, tx, project, binding)
		if err != nil {
			return err
		}
		evidence, err := publicArtifactEvidence(binding.Type, artifact.Payload)
		if err != nil {
			return err
		}
		out.Artifacts = append(out.Artifacts, RunArtifactDetail{binding, artifact.Digest, artifact.Sources, evidence})
	}
	return nil
}

// Only typed public payloads are exposed. Unknown artifacts remain navigable by
// identity/digest; neither arbitrary bytes nor filesystem references are served.
func publicArtifactEvidence(kind string, raw []byte) (any, error) {
	switch kind {
	case "flow.development.review_result":
		var value ReviewVerdict
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		value.Binding.Gate.Path = ""
		return value, nil
	case "flow.development.gate_report":
		var value ReviewGateEvidence
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		value.Binding.Gate.Path = ""
		return value, nil
	case "flow.development.publication_result":
		var value IntegrationConfirmationEvidence
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		return struct {
			Intent, Reservation, RunID, IntegrationBranchRef, ObservedHead string
			Binding                                                        ReviewBinding
		}{value.Intent, value.Reservation, value.RunID, value.IntegrationBranchRef, value.ObservedHead, publicReviewBinding(value.Binding)}, nil
	default:
		return nil, nil
	}
}

func publicReviewBinding(value ReviewBinding) ReviewBinding {
	value.Gate.Path = ""
	return value
}
