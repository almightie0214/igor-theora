package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// ReadFixAssignment authenticates the active Fix claim and its sealed assignment
// against the accepted source Review, branch round and exact implementation input.
// Bridge must use this boundary before Studio admission, not decode arbitrary JSON.
func (r Root) ReadFixAssignment(ctx context.Context, q ExecutionRequest) (FixAssignment, error) {
	material, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		return FixAssignment{}, err
	}
	a, err := DecodeFixAssignment(material.Inputs["assignment"].Payload)
	if err != nil {
		return a, err
	}
	if a.Lineage.Project != string(q.Project) || a.Lineage.Goal != string(q.Goal) || a.Lineage.Task != string(q.Task) || a.Lineage.FinalizationNodeRun != material.Inputs["implementation"].Binding.ProducerRun || a.Lineage.ImplementationDigest != material.Inputs["implementation"].Digest {
		return FixAssignment{}, ErrInvalidResult
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT definition FROM flow_graphs WHERE project=? AND id=? AND revision=? AND task_id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Task).Scan(&raw); err != nil {
			return err
		}
		var g ExecutionGraph
		if json.Unmarshal(raw, &g) != nil {
			return ErrInvalidResult
		}
		binding, ok := developmentBinding(g, q.Node)
		if !ok || binding.Stage != DevelopmentFix || binding.Round != a.Round {
			return ErrInvalidResult
		}
		var source NodeID
		var inputs []byte
		if err := tx.QueryRowContext(ctx, `SELECT node_id,result,fixed_inputs FROM flow_runs WHERE project=? AND id=? AND graph_id=? AND state='succeeded'`, q.Project, a.Lineage.SourceRun, q.ExecutionGraph.ID).Scan(&source, &raw, &inputs); err != nil {
			return err
		}
		prior, ok := developmentBinding(g, source)
		if !ok || prior.Stage != DevelopmentReview || prior.BranchID != binding.BranchID || prior.Round+1 != binding.Round {
			return ErrInvalidResult
		}
		return matchFixSource(raw, inputs, material.Inputs["implementation"].Binding, a.Review)
	})
	if err != nil {
		return FixAssignment{}, err
	}
	return a, nil
}

func matchFixSource(raw, inputs []byte, implementation ArtifactBinding, expected ReviewVerdict) error {
	var fixed map[string]ArtifactBinding
	if json.Unmarshal(inputs, &fixed) != nil || fixed["implementation"] != implementation {
		return ErrInvalidResult
	}
	var result SettleCommand
	if json.Unmarshal(raw, &result) != nil || result.Outcome != string(DevelopmentChangesRequested) || len(result.Outputs) != 1 {
		return ErrInvalidResult
	}
	var verdict ReviewVerdict
	if decodeReviewJSON(result.Outputs[0].Payload, &verdict) != nil || !reflect.DeepEqual(verdict, expected) {
		return ErrInvalidResult
	}
	return nil
}
