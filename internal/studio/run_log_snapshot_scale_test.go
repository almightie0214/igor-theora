package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestRunLogSnapshotSkipsUnrelatedBodiesAtScale(t *testing.T) {
	for _, unrelated := range []int{100, 10_000} {
		t.Run(fmt.Sprintf("unrelated_%d", unrelated), func(t *testing.T) {
			_, s := openJournal(t, filepath.Join(t.TempDir(), "snapshot-scale.sqlite"))
			command := manifestFixture(t, s)
			command.Origin.NodeRun.ExecutionGraph = json.RawMessage(`{"ID":"graph","Revision":1}`)
			manifest, err := s.Admit(t.Context(), command)
			if err != nil {
				t.Fatal(err)
			}
			selected := mustAppendSnapshotBatch(t, s, command.Lane, manifest.ID, "selected-dispatch", publicBatch("selected-invocation", "selected-item", "selected-event", "selected"))
			unrelatedBytes := seedMalformedUnrelatedRunLogBodies(t, s, manifest.Admission, unrelated)
			started := time.Now()
			cut, err := s.OpenRunLogSnapshot(t.Context(), command.Lane.Room.Project, command.Origin.NodeRun.Goal, command.Origin.NodeRun.Task)
			if err != nil || len(cut.Candidates()) != 1 {
				t.Fatal(cut, err)
			}
			if err = cut.SelectCandidates(cut.Candidates()); err != nil {
				t.Fatal(err)
			}
			batches := flattenRunLogPages(drainRunLogSnapshot(t, cut, MaxRunLogBatchBytes))
			if len(batches) != 1 || batches[0].Sequence != selected.Sequence {
				t.Fatal("unrelated body was decoded or selected", len(batches), err)
			}
			t.Logf("unrelated_runs=%d unrelated_body_bytes_not_deserialized=%d selected_body_count=1 selected_body_bytes=%d duration=%s", unrelated, unrelatedBytes, selected.bytes, time.Since(started))
		})
	}
}

func seedMalformedUnrelatedRunLogBodies(t *testing.T, s *Store, base AdmissionSnapshot, count int) int {
	t.Helper()
	const payload = "not-json"
	digest := sha256.Sum256([]byte(payload))
	constituents := []byte(`["unrelated"]`)
	ctx := t.Context()
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		for index := range count {
			run, nodeRun := fmt.Sprintf("unrelated-run-%05d", index), fmt.Sprintf("unrelated-node-%05d", index)
			admission := base
			node := *base.Origin.NodeRun
			node.RunID, node.Task = nodeRun, "unrelated-task"
			admission.Origin.NodeRun = &node
			raw, err := json.Marshal(admission)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO studio_runs(run_id,project,node_run,lane,admission) VALUES(?,?,?,?,?)`, run, base.Lane.Room.Project, nodeRun, base.Lane.ID, raw); err != nil {
				return err
			}
			result, err := tx.ExecContext(ctx, `INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?)`, run, "unrelated-observation", "public_observation", "unrelated-invocation", "unrelated", digest[:])
			if err != nil {
				return err
			}
			sequence, err := result.LastInsertId()
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO studio_run_log_observations(sequence,dispatch,target,target_id,constituents,payload,payload_bytes) VALUES(?,?,?,?,?,?,?)`, sequence, "unrelated-dispatch", "item", "unrelated-item", constituents, []byte(payload), len(payload)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count * len(payload)
}
