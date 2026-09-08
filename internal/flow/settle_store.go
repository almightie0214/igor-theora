package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
)

func persistArtifacts(ctx context.Context, tx *sql.Tx, c SettleCommand, receipt *SettleReceipt) error {
	for _, a := range c.Outputs {
		idHash := commandDigest("artifact", []string{string(c.Project), c.RunID, a.Port})
		id := hex.EncodeToString(idHash[:])
		payload := append([]byte{}, a.Payload...)
		_, err := tx.ExecContext(ctx, `INSERT INTO flow_artifacts VALUES(?,?,?,?,?,?,?,?)`, c.Project, id, a.Type, a.Version, a.Digest[:], payload, c.RunID, a.Port)
		if err != nil {
			return err
		}
		for _, source := range a.Sources {
			var exists int
			err := tx.QueryRowContext(ctx, "SELECT 1 FROM flow_artifacts WHERE project=? AND id=?", c.Project, source).Scan(&exists)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInvalidResult
			}
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO flow_artifact_sources VALUES(?,?,?)", c.Project, id, source); err != nil {
				return err
			}
		}
		receipt.Artifacts[a.Port] = ArtifactBinding{ID: id, Project: c.Project, ProducerRun: c.RunID, Type: a.Type, Version: a.Version}
	}
	return nil
}
func persistSuccess(ctx context.Context, tx *sql.Tx, c SettleCommand, q ExecutionRequest, digest [32]byte, payload SettleCommand) error {
	payload.CommandID = c.CommandID
	_, err := tx.ExecContext(ctx, `UPDATE flow_runs SET state='succeeded',result_id=?,result_digest=?,result=?,checkpoint=? WHERE project=? AND id=?`, c.ResultID, digest[:], canonicalJSON(payload), c.Checkpoint, c.Project, c.RunID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_nodes SET state='succeeded',accepted_run_id=?,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, c.RunID, canonicalJSON([]DecisionReason{{Code: "result_accepted"}}), c.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM flow_slots WHERE project=? AND run_id=? AND epoch=? AND claim_token=? AND state='active'", c.Project, c.RunID, c.Epoch, c.ClaimToken)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrStaleRun
	}
	return nil
}
func settleProjections(ctx context.Context, tx *sql.Tx, q ExecutionRequest, capacity int) error {
	s, o, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal}, capacity)
	if err != nil {
		return err
	}
	d, err := DecideFrontier(q.Project, q.Goal, s, o)
	if err != nil {
		return err
	}
	for _, t := range orderedTasks(s.Bundle) {
		for _, n := range orderedNodes(t.Graph) {
			v := d.Nodes[n.ID]
			if s.Nodes[n.ID].State == v.State {
				continue
			}
			_, err = tx.ExecContext(ctx, "UPDATE flow_nodes SET state=?,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", v.State, canonicalJSON(v.Reasons), q.Project, t.Graph.Revision.ID, t.Graph.Revision.Revision, n.ID)
			if err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE flow_tasks SET state=? WHERE project=? AND id=?", d.Tasks[t.ID], q.Project, t.ID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE flow_goals SET state=? WHERE project=? AND id=?", d.Goal, q.Project, q.Goal); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO flow_events(project,schema_version,entity_id,run_id,evidence) VALUES(?,1,?,?,?)", q.Project, q.Goal, q.RunID, canonicalJSON(d)); err != nil {
		return err
	}
	return persistIntegrationReady(ctx, tx, s)
}
func loadAcceptedOutputs(ctx context.Context, tx *sql.Tx, s *DecisionSnapshot) error {
	ids := make([]NodeID, 0, len(s.Nodes))
	for id := range s.Nodes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		n := s.Nodes[id]
		if n.State != NodeSucceeded {
			continue
		}
		confirmed, err := loadConfirmedOutputs(ctx, tx, s.Bundle.Project, n.AcceptedRun, &n)
		if err != nil {
			return err
		}
		if confirmed {
			s.Nodes[id] = n
			continue
		}
		var data []byte
		if err := tx.QueryRowContext(ctx, "SELECT result FROM flow_runs WHERE project=? AND id=? AND state='succeeded'", s.Bundle.Project, n.AcceptedRun).Scan(&data); err != nil {
			return err
		}
		var result SettleCommand
		if err := json.Unmarshal(data, &result); err != nil {
			return err
		}
		n.Outcome = result.Outcome
		outputs, err := readRunArtifacts(ctx, tx, s.Bundle.Project, n.AcceptedRun)
		if err != nil {
			return err
		}
		n.Outputs = outputs
		s.Nodes[id] = n
	}
	return nil
}
func readRunArtifacts(ctx context.Context, tx *sql.Tx, p ProjectKey, run string) (map[string]ArtifactBinding, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,output_port,content_type,version,digest,payload FROM flow_artifacts WHERE project=? AND producer_run_id=?", p, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]ArtifactBinding)
	for rows.Next() {
		a := ArtifactBinding{Project: p, ProducerRun: run}
		var port string
		var digest, payload []byte
		if err := rows.Scan(&a.ID, &port, &a.Type, &a.Version, &digest, &payload); err != nil {
			return nil, err
		}
		if !equalDigest(digest, sha256.Sum256(payload)) {
			return nil, &IntegrityError{Detail: "Artifact digest mismatch"}
		}
		out[port] = a
	}
	return out, rows.Err()
}
