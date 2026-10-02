package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"unicode/utf8"
)

const MaxRunLogBatchBytes = 1 << 20

const runLogObservationSchema = `
CREATE TABLE IF NOT EXISTS studio_run_log_observations (
 sequence INTEGER PRIMARY KEY REFERENCES studio_run_evidence(sequence),
 dispatch TEXT NOT NULL,
 target TEXT NOT NULL CHECK(target IN ('dispatch','item','call','record')),
 target_id TEXT NOT NULL,
 constituents BLOB NOT NULL,
 payload BLOB NOT NULL CHECK(length(payload)>0 AND length(payload)<=1048576),
 payload_bytes INTEGER NOT NULL CHECK(payload_bytes=length(payload))
);
CREATE INDEX IF NOT EXISTS studio_run_log_observations_dispatch ON studio_run_log_observations(dispatch,sequence);
CREATE TRIGGER IF NOT EXISTS studio_run_log_observations_no_update BEFORE UPDATE ON studio_run_log_observations BEGIN SELECT RAISE(ABORT,'append-only run log observation'); END;
CREATE TRIGGER IF NOT EXISTS studio_run_log_observations_no_delete BEFORE DELETE ON studio_run_log_observations BEGIN SELECT RAISE(ABORT,'append-only run log observation'); END;
`

type RunLogBatch struct {
	Sequence     int64
	RecordedAt   string
	Run          AgentRunID
	Dispatch     string
	Target       string
	TargetID     string
	Constituents []string
	Observations []RunLogPublicObservation
	bytes        int
	project      string
}

type RunLogPublication struct {
	Batch           RunLogBatch
	CatchUpRequired bool
	Through         int64
}

type preparedRunLogBatch struct {
	batch        RunLogBatch
	evidence     EvidenceCommand
	constituents []byte
	payload      []byte
	disabled     bool
}

type storedRunLogBatch struct {
	constituents []byte
	payload      []byte
	digest       []byte
	kind         string
}

type runLogCommit []RunLogBatch

func (c *runLogCommit) appendPreparedTx(ctx context.Context, tx *sql.Tx, prepared preparedRunLogBatch) error {
	if prepared.disabled {
		return nil
	}
	const savepoint = "run_log_projection"
	if _, err := tx.ExecContext(ctx, "SAVEPOINT "+savepoint); err != nil {
		return nil
	}
	batch, inserted, err := appendRunLogBatchTx(ctx, tx, prepared)
	if err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO "+savepoint)
		_, _ = tx.ExecContext(ctx, "RELEASE "+savepoint)
		return nil
	}
	if _, err = tx.ExecContext(ctx, "RELEASE "+savepoint); err != nil {
		return nil
	}
	if inserted {
		*c = append(*c, batch)
	}
	return nil
}

func prepareRunLogUpdate(run AgentRunID, dispatch string, observation RunLogPublicObservation) (preparedRunLogBatch, error) {
	prepared, err := prepareRunLogBatch(run, dispatch, []RunLogPublicObservation{observation})
	if err != nil {
		return preparedRunLogBatch{disabled: true}, nil
	}
	return prepared, nil
}

func (c runLogCommit) publishLocked(store *Store) {
	for _, batch := range c {
		store.publishRunLogLocked(batch)
	}
}

func publicRunLogUpdate(constituent, invocation, target, targetID, kind, name, status string) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: constituent, Invocation: invocation, Target: target, TargetID: targetID, Kind: kind, Name: name, Status: status}
}

func prepareRunLogBatch(run AgentRunID, dispatch string, observations []RunLogPublicObservation) (preparedRunLogBatch, error) {
	if !validKey(string(run)) || !validKey(dispatch) || len(observations) == 0 {
		return preparedRunLogBatch{}, ErrConflict
	}
	target, targetID, invocation, constituents, err := runLogBatchIdentity(observations)
	if err != nil {
		return preparedRunLogBatch{}, err
	}
	identity, err := json.Marshal(struct {
		Dispatch     string
		Constituents []string
	}{dispatch, constituents})
	if err != nil {
		return preparedRunLogBatch{}, err
	}
	payload, err := json.Marshal(observations)
	if err != nil || len(payload) > MaxRunLogBatchBytes {
		return preparedRunLogBatch{}, errors.Join(ErrConflict, err)
	}
	constituentBytes, err := json.Marshal(constituents)
	if err != nil {
		return preparedRunLogBatch{}, err
	}
	digest := sha256.Sum256(payload)
	identityDigest := sha256.Sum256(identity)
	command := "run-log/" + hex.EncodeToString(identityDigest[:])
	return preparedRunLogBatch{
		batch:        RunLogBatch{Run: run, Dispatch: dispatch, Target: target, TargetID: targetID, Constituents: constituents, Observations: slices.Clone(observations), bytes: len(payload)},
		evidence:     EvidenceCommand{Run: run, Command: command, Kind: "public_observation", Invocation: invocation, Reference: command, Digest: digest},
		constituents: constituentBytes,
		payload:      payload,
	}, nil
}

func runLogBatchIdentity(observations []RunLogPublicObservation) (target, targetID, invocation string, constituents []string, err error) {
	target, targetID, invocation = observations[0].Target, observations[0].TargetID, observations[0].Invocation
	if !validRunLogTarget(target) || !validKey(targetID) {
		return "", "", "", nil, ErrConflict
	}
	constituents = make([]string, len(observations))
	seen := make(map[string]bool, len(observations))
	for i, observation := range observations {
		if !validRunLogObservation(observation) || !sameRunLogObservationScope(observation, invocation, target, targetID) {
			return "", "", "", nil, ErrConflict
		}
		if seen[observation.Constituent] {
			return "", "", "", nil, ErrConflict
		}
		seen[observation.Constituent] = true
		constituents[i] = observation.Constituent
	}
	return target, targetID, invocation, constituents, nil
}

func sameRunLogObservationScope(observation RunLogPublicObservation, invocation, target, targetID string) bool {
	return observation.Invocation == invocation && observation.Target == target && observation.TargetID == targetID
}

func validRunLogTarget(target string) bool {
	return target == "dispatch" || target == "item" || target == "call" || target == "record"
}

func validRunLogObservation(observation RunLogPublicObservation) bool {
	if observation.TextSource != "" && (observation.TextSource != "assistant_commentary" || observation.Kind != "text_append") {
		return false
	}
	if !validKey(observation.Constituent) || !validKey(observation.Invocation) || !validRunLogTarget(observation.Target) || !validKey(observation.TargetID) || !validKey(observation.Kind) || !utf8.ValidString(observation.Text) {
		return false
	}
	for _, value := range []string{observation.Name, observation.Status, observation.Category, observation.Action, observation.Subject, observation.Summary} {
		if value != "" && !validKey(value) {
			return false
		}
	}
	return validRunLogMeaning(observation)
}

func validRunLogMeaning(observation RunLogPublicObservation) bool {
	meaning := observation.Category != "" || observation.Action != "" || observation.Subject != "" || observation.Summary != ""
	if observation.Target != "call" || observation.Kind != "call" {
		return !meaning
	}
	if observation.Name == "" || observation.Status != "" {
		return false
	}
	if !meaning {
		return true
	}
	return observation.Category != "" && observation.Action != "" && observation.Summary != ""
}

func (s *Store) appendRunLogBatch(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, observations []RunLogPublicObservation) (RunLogBatch, error) {
	prepared, err := prepareRunLogBatch(run, dispatch, observations)
	if err != nil {
		return RunLogBatch{}, err
	}
	prepared.evidence.Lane = lane
	s.writer.Lock()
	defer s.writer.Unlock()
	var publish bool
	// This transaction contains only public log evidence, never metadata.
	err = s.transactionLocked(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		batch, inserted, err := appendRunLogBatchTx(ctx, tx, prepared)
		prepared.batch, publish = batch, inserted
		return err
	}, false)
	if err != nil {
		return RunLogBatch{}, err
	}
	if publish {
		s.publishRunLogLocked(prepared.batch)
	}
	return prepared.batch, nil
}

func (s *Store) runLogPublicSink(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) RunLogPublicSink {
	return func(observations []RunLogPublicObservation) error {
		for start := 0; start < len(observations); {
			end := start + 1
			for end < len(observations) && observations[end].Target == observations[start].Target && observations[end].TargetID == observations[start].TargetID {
				end++
			}
			persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			_, err := s.appendRunLogBatch(persist, lane, run, dispatch, observations[start:end])
			cancel()
			if err != nil {
				return err
			}
			start = end
		}
		return nil
	}
}

func appendRunLogBatchTx(ctx context.Context, tx *sql.Tx, prepared preparedRunLogBatch) (RunLogBatch, bool, error) {
	if err := tx.QueryRowContext(ctx, `SELECT project FROM studio_runs WHERE run_id=?`, prepared.evidence.Run).Scan(&prepared.batch.project); err != nil {
		return RunLogBatch{}, false, err
	}
	var sequence int64
	err := tx.QueryRowContext(ctx, `SELECT sequence FROM studio_run_evidence WHERE run_id=? AND command=?`, prepared.evidence.Run, prepared.evidence.Command).Scan(&sequence)
	if err == nil {
		stored, found, err := readRunLogBatchTx(ctx, tx, prepared.evidence.Run, sequence)
		if err != nil {
			return RunLogBatch{}, false, err
		}
		if _, err = appendEvidenceTx(ctx, tx, prepared.evidence); err != nil {
			return RunLogBatch{}, false, err
		}
		if !found {
			return RunLogBatch{}, false, nil
		}
		if !sameRunLogBatch(stored, prepared.batch) {
			return RunLogBatch{}, false, ErrConflict
		}
		return stored, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return RunLogBatch{}, false, err
	}
	evidence, err := appendEvidenceTx(ctx, tx, prepared.evidence)
	if err != nil {
		return RunLogBatch{}, false, err
	}
	prepared.batch.Sequence, prepared.batch.RecordedAt = evidence.Sequence, evidence.RecordedAt
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_run_log_observations(sequence,dispatch,target,target_id,constituents,payload,payload_bytes) VALUES(?,?,?,?,?,?,?)`, evidence.Sequence, prepared.batch.Dispatch, prepared.batch.Target, prepared.batch.TargetID, prepared.constituents, prepared.payload, len(prepared.payload))
	return prepared.batch, err == nil, err
}

func sameRunLogBatch(a, b RunLogBatch) bool {
	return a.Run == b.Run && a.Dispatch == b.Dispatch && a.Target == b.Target && a.TargetID == b.TargetID && slices.Equal(a.Constituents, b.Constituents) && slices.Equal(a.Observations, b.Observations)
}

func readRunLogBatchTx(ctx context.Context, tx *sql.Tx, run AgentRunID, sequence int64) (RunLogBatch, bool, error) {
	batch := RunLogBatch{Sequence: sequence, Run: run}
	stored, err := loadRunLogBatchRow(ctx, tx, &batch)
	if errors.Is(err, sql.ErrNoRows) {
		return RunLogBatch{}, false, nil
	}
	if err != nil {
		return RunLogBatch{}, false, err
	}
	if err := decodeRunLogBatch(&batch, stored); err != nil {
		return RunLogBatch{}, false, err
	}
	return batch, true, nil
}

func loadRunLogBatchRow(ctx context.Context, tx *sql.Tx, batch *RunLogBatch) (storedRunLogBatch, error) {
	var stored storedRunLogBatch
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(t.recorded_at,''),o.dispatch,o.target,o.target_id,o.constituents,o.payload,o.payload_bytes,e.kind,e.digest,r.project FROM studio_run_log_observations o JOIN studio_run_evidence e ON e.sequence=o.sequence LEFT JOIN studio_run_log_times t ON t.sequence=o.sequence JOIN studio_runs r ON r.run_id=e.run_id WHERE o.sequence=? AND e.run_id=?`, batch.Sequence, batch.Run).Scan(&batch.RecordedAt, &batch.Dispatch, &batch.Target, &batch.TargetID, &stored.constituents, &stored.payload, &batch.bytes, &stored.kind, &stored.digest, &batch.project)
	return stored, err
}

func decodeRunLogBatch(batch *RunLogBatch, stored storedRunLogBatch) error {
	payloadDigest := sha256.Sum256(stored.payload)
	if stored.kind != "public_observation" || batch.bytes != len(stored.payload) || batch.bytes > MaxRunLogBatchBytes || !bytes.Equal(stored.digest, payloadDigest[:]) {
		return ErrConflict
	}
	if json.Unmarshal(stored.constituents, &batch.Constituents) != nil {
		return ErrConflict
	}
	if json.Unmarshal(stored.payload, &batch.Observations) != nil {
		return ErrConflict
	}
	return validateStoredRunLogBatch(*batch)
}

func validateStoredRunLogBatch(batch RunLogBatch) error {
	if len(batch.Observations) == 0 || len(batch.Constituents) != len(batch.Observations) {
		return ErrConflict
	}
	if !validRunLogTarget(batch.Target) || !validKey(batch.TargetID) || !validKey(batch.Dispatch) {
		return ErrConflict
	}
	invocation := batch.Observations[0].Invocation
	for i, observation := range batch.Observations {
		if !validRunLogObservation(observation) || observation.Constituent != batch.Constituents[i] || !sameRunLogObservationScope(observation, invocation, batch.Target, batch.TargetID) {
			return ErrConflict
		}
	}
	return nil
}

func (s *Store) ReplayRunLog(ctx context.Context, lane LaneRef, run AgentRunID, after, through int64, budget int) ([]RunLogBatch, error) {
	if after < 0 || through < after || budget < 1 {
		return nil, ErrConflict
	}
	manifest, err := s.Manifest(ctx, lane, run)
	if err != nil || manifest.Admission.Origin.WorkExecution == nil {
		return nil, errors.Join(ErrConflict, err)
	}
	origin := manifest.Admission.Origin.WorkExecution
	candidate := RunLogCandidate{Manifest: ExecutionRun{ID: run, Execution: origin.RunID, Goal: origin.Goal, Task: origin.Task, WorkUnit: origin.WorkUnit, Lane: lane}, Executor: origin.ExecutorKey}
	page, err := s.ReplayRunLogs(ctx, []RunLogReplaySource{{Candidate: candidate, After: after}}, through, budget)
	return page.Batches, err
}
