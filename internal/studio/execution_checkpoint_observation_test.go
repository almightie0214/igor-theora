package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecutionOwnerObservesRetainedProgressWithoutChangingLoop(t *testing.T) {
	s, manifest := checkpointObservationFixture(t)
	insertObservationProgress(t, s, manifest.ID, 1, "")
	latest := insertObservationProgress(t, s, manifest.ID, 62, "")
	before := observedLoopStorage(t, s, manifest.ID)
	owners, err := s.QueryExecutionRunOwners(t.Context(), "p", []string{manifest.Admission.Origin.WorkExecution.RunID})
	if err != nil || len(owners) != 1 || owners[0].Loop == nil || owners[0].Loop.Checkpoint == nil {
		t.Fatal("retained checkpoint missing from original owner query", owners, err)
	}
	checkpoint := owners[0].Loop.Checkpoint
	if checkpoint.State != "retained" || checkpoint.Digest != sha256.Sum256(latest) || checkpoint.Reference != "studio-run:"+string(manifest.ID)+"/checkpoints" || !checkpoint.Available {
		t.Fatal("retained source reference or digest changed", checkpoint)
	}
	if after := observedLoopStorage(t, s, manifest.ID); !bytes.Equal(before, after) {
		t.Fatal("read-only observation rewrote loop pointer or result")
	}
}

func TestExecutionOwnerKeepsExactCheckpointPointer(t *testing.T) {
	s, manifest := checkpointObservationFixture(t)
	pointed := insertObservationProgress(t, s, manifest.ID, 1, "")
	insertObservationProgress(t, s, manifest.ID, 62, "")
	if _, err := s.db.Exec(`UPDATE studio_loops SET checkpoint=?,checkpoint_digest=? WHERE run_id=?`, fmt.Sprintf("progress/%s/1", manifest.ID), responseDigest(pointed), manifest.ID); err != nil {
		t.Fatal(err)
	}
	owners, err := s.QueryExecutionRunOwners(t.Context(), "p", []string{manifest.Admission.Origin.WorkExecution.RunID})
	if err != nil || len(owners) != 1 || owners[0].Loop == nil || owners[0].Loop.Checkpoint == nil {
		t.Fatal(owners, err)
	}
	checkpoint := owners[0].Loop.Checkpoint
	if checkpoint.Digest != sha256.Sum256(pointed) || checkpoint.State == "retained" {
		t.Fatal("exact pointer replaced by latest progress", checkpoint)
	}
	if _, err := s.db.Exec(`UPDATE studio_loops SET checkpoint_digest=? WHERE run_id=?`, make([]byte, sha256.Size), manifest.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.QueryExecutionRunOwners(t.Context(), "p", []string{manifest.Admission.Origin.WorkExecution.RunID})
	if !errors.Is(err, ErrConflict) {
		t.Fatal("mismatched exact pointer digest accepted", err)
	}
}

func TestExecutionOwnerRejectsInvalidRetainedCheckpoint(t *testing.T) {
	for _, invalid := range []string{"{", `{"Step":61,"Invocation":"@run@-inv-62"}`, `{"Step":62,"Invocation":"foreign-inv-62"}`, `{"Step":62,"Invocation":"@run@-inv-0"}`, `{"Step":62,"Invocation":"@run@-inv-062"}`} {
		t.Run(invalid, func(t *testing.T) {
			s, manifest := checkpointObservationFixture(t)
			insertObservationProgress(t, s, manifest.ID, 1, "")
			insertObservationProgress(t, s, manifest.ID, 62, strings.ReplaceAll(invalid, "@run@", string(manifest.ID)))
			_, err := s.QueryExecutionRunOwners(t.Context(), "p", []string{manifest.Admission.Origin.WorkExecution.RunID})
			if !errors.Is(err, ErrConflict) {
				t.Fatal("invalid retained progress accepted", err)
			}
		})
	}
}

func TestExecutionOwnerRejectsEmptyPointerWithDigest(t *testing.T) {
	s, manifest := checkpointObservationFixture(t)
	insertObservationProgress(t, s, manifest.ID, 62, "")
	if _, err := s.db.Exec(`UPDATE studio_loops SET checkpoint_digest=? WHERE run_id=?`, make([]byte, sha256.Size), manifest.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.QueryExecutionRunOwners(t.Context(), "p", []string{manifest.Admission.Origin.WorkExecution.RunID})
	if !errors.Is(err, ErrConflict) {
		t.Fatal("empty pointer digest inconsistency hidden by retained progress", err)
	}
}

func checkpointObservationFixture(t *testing.T) (*Store, RunManifest) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "checkpoint-observation.sqlite"))
	manifest, err := admitSessionFixture(s, t.Context(), manifestFixture(t, s))
	if err != nil {
		t.Fatal(err)
	}
	result, _, err := s.beginLoop(t.Context(), LoopCommand{Lane: manifest.Admission.Lane, Run: manifest.ID})
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.ManifestDigest, result.Outcome = manifest.ID, manifest.Digest, "execution_investigation_required"
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE studio_loops SET state='terminal',phase='dispatch',result=? WHERE run_id=?`, raw, manifest.ID); err != nil {
		t.Fatal(err)
	}
	return s, manifest
}

func insertObservationProgress(t *testing.T, s *Store, run AgentRunID, step uint64, invalid string) []byte {
	t.Helper()
	raw, err := json.Marshal(ProgressCheckpoint{Step: step, Invocation: fmt.Sprintf("%s-inv-%d", run, step), ContextView: "private-observation-view"})
	if err != nil {
		t.Fatal(err)
	}
	if invalid != "" {
		raw = []byte(invalid)
	}
	if _, err := s.db.Exec(`INSERT INTO studio_progress(run_id,step,checkpoint) VALUES(?,?,?)`, run, step, raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func observedLoopStorage(t *testing.T, s *Store, run AgentRunID) []byte {
	t.Helper()
	var checkpoint string
	var digest, result []byte
	if err := s.db.QueryRow(`SELECT checkpoint,checkpoint_digest,result FROM studio_loops WHERE run_id=?`, run).Scan(&checkpoint, &digest, &result); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(struct {
		Pointer        string
		Digest, Result []byte
	}{checkpoint, digest, result})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
