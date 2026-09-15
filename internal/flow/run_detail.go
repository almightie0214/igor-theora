package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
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
	Executor                              string
	ResultID, Class, Outcome, EffectState string
	Artifacts                             []RunArtifactDetail
}

type RunArtifactDetail struct {
	Binding  ArtifactBinding
	Digest   [32]byte
	Sources  []string
	Evidence any
}

func (r Root) QueryRunDetail(ctx context.Context, project ProjectKey, goal GoalID, run string) (out RunDetail, err error) {
	out.Project, out.Goal = project, goal
	_, err = r.queryRuntime(ctx, project, goal, func(tx *sql.Tx, _ RuntimeQuery) error {
		var definition, result []byte
		err := tx.QueryRowContext(ctx, `SELECT r.id,g.task_id,r.node_id,r.graph_id,r.graph_revision,r.ordinal,r.state,COALESCE(s.state,''),g.definition,r.result
 FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 LEFT JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id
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
		return readRunDetailArtifacts(ctx, tx, project, run, &out)
	})
	if err != nil {
		return RunDetail{}, err
	}
	return out, nil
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
