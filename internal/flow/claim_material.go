package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

// ClaimMaterial is an owned immutable projection, available only to the exact
// active claim. Payloads are bounded by the existing Artifact storage contract.
type ClaimMaterial struct {
	GoalObjective string
	TaskObjective string
	Node          Node
	Inputs        map[string]ClaimArtifact
}
type ClaimArtifact struct {
	Binding ArtifactBinding
	Digest  [32]byte
	Payload []byte
	Sources []string
}

// ReadClaimMaterial neither enumerates arbitrary artifacts nor grants execution
// authority. It authenticates the complete receipt before reading fixed revisions.
func (r Root) ReadClaimMaterial(ctx context.Context, q ExecutionRequest) (out ClaimMaterial, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.admission.Lock()
	defer s.admission.Unlock()
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed || s.runtime.epoch == 0 || s.runtime.epoch != q.Epoch {
		return out, ErrStaleRun
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = authenticateMaterialClaim(ctx, tx, q); err != nil {
		return out, err
	}
	out, err = readClaimDefinition(ctx, tx, q)
	if err != nil {
		return ClaimMaterial{}, err
	}
	return readClaimInputs(ctx, tx, q, out)
}

func readClaimDefinition(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (out ClaimMaterial, err error) {
	var raw, digest []byte
	err = tx.QueryRowContext(ctx, `SELECT definition,content_digest FROM flow_graphs WHERE project=? AND id=? AND revision=? AND goal_id=? AND kind='task'`, q.Project, q.TaskGraph.ID, q.TaskGraph.Revision, q.Goal).Scan(&raw, &digest)
	if err != nil {
		return out, err
	}
	var b GoalBundle
	if err = json.Unmarshal(raw, &b); err != nil {
		return out, err
	}
	if !equalDigest(digest, canonicalBundle(b).Graph.ContentDigest) || b.Project != q.Project || b.ID != q.Goal || b.Graph != q.TaskGraph {
		return out, ErrStaleRun
	}
	out.GoalObjective = objectiveMaterial(b.Objective, b.Description)
	for _, task := range b.Tasks {
		if task.ID != q.Task || task.Graph.Revision != q.ExecutionGraph {
			continue
		}
		out.TaskObjective = objectiveMaterial(task.Objective, task.Description)
		for _, node := range task.Graph.Nodes {
			if node.ID == q.Node {
				out.Node = node
			}
		}
	}
	if out.Node.ID != q.Node || out.Node.ExecutorKey != q.ExecutorKey || out.TaskObjective == "" {
		return ClaimMaterial{}, ErrStaleRun
	}
	return out, nil
}

// The display title remains separate; execution consumes the complete authored
// instructions without trimming or dropping whitespace in either text field.
func objectiveMaterial(title, description string) string {
	if description == "" {
		return title
	}
	return title + "\n\n" + description
}

func readClaimInputs(ctx context.Context, tx *sql.Tx, q ExecutionRequest, out ClaimMaterial) (ClaimMaterial, error) {
	out.Inputs = make(map[string]ClaimArtifact)
	for port, binding := range q.Inputs {
		a, e := readClaimArtifact(ctx, tx, q.Project, binding)
		if e != nil {
			return ClaimMaterial{}, e
		}
		matched := false
		for _, p := range out.Node.Inputs {
			if p.Name == port && p.Type == binding.Type && p.Version == binding.Version {
				matched = true
			}
		}
		if !matched {
			return ClaimMaterial{}, ErrStaleRun
		}
		out.Inputs[port] = a
	}
	if len(out.Inputs) != len(out.Node.Inputs) {
		return ClaimMaterial{}, ErrStaleRun
	}
	return out, nil
}

func authenticateMaterialClaim(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	var state, token string
	var epoch int64
	err := tx.QueryRowContext(ctx, `SELECT r.state,r.epoch,r.claim_token FROM flow_runs r JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id AND s.epoch=r.epoch AND s.claim_token=r.claim_token AND s.state='active' WHERE r.project=? AND r.id=?`, q.Project, q.RunID).Scan(&state, &epoch, &token)
	if err != nil {
		return errors.Join(ErrStaleRun, err)
	}
	if state != "running" || epoch != q.Epoch || token != q.ClaimToken {
		return ErrStaleRun
	}
	rows, err := tx.QueryContext(ctx, `SELECT evidence FROM flow_events WHERE project=? AND run_id=? AND command_id IS NOT NULL`, q.Project, q.RunID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var receipt ClaimReceipt
		if json.Unmarshal(raw, &receipt) == nil && receipt.Request != nil && reflect.DeepEqual(*receipt.Request, q) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return ErrStaleRun
}

func readClaimArtifact(ctx context.Context, tx *sql.Tx, project ProjectKey, binding ArtifactBinding) (a ClaimArtifact, err error) {
	if binding.Project != project {
		return a, ErrStaleRun
	}
	a.Binding = ArtifactBinding{Project: project, ID: binding.ID}
	var digest []byte
	err = tx.QueryRowContext(ctx, `SELECT content_type,version,producer_run_id,digest,payload FROM flow_artifacts WHERE project=? AND id=?`, project, binding.ID).Scan(&a.Binding.Type, &a.Binding.Version, &a.Binding.ProducerRun, &digest, &a.Payload)
	if err != nil {
		return a, err
	}
	a.Digest = sha256.Sum256(a.Payload)
	if a.Binding != binding || !equalDigest(digest, a.Digest) || a.Payload == nil {
		return a, ErrStaleRun
	}
	rows, err := tx.QueryContext(ctx, `SELECT source_id FROM flow_artifact_sources WHERE project=? AND artifact_id=? ORDER BY source_id`, project, binding.ID)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return a, err
		}
		a.Sources = append(a.Sources, source)
	}
	return a, rows.Err()
}
