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
}

type storedRunLogBatch struct {
	constituents []byte
	payload      []byte
	digest       []byte
	kind         string
}

type runLogCommit []RunLogBatch

func (c *runLogCommit) appendPreparedTx(ctx context.Context, tx *sql.Tx, prepared preparedRunLogBatch) error {
	batch, inserted, err := appendRunLogBatchTx(ctx, tx, prepared)
	if inserted {
		*c = append(*c, batch)
	}
	return err
}

func prepareRunLogUpdate(run AgentRunID, dispatch string, observation RunLogPublicObservation) (preparedRunLogBatch, error) {
	return prepareRunLogBatch(run, dispatch, []RunLogPublicObservation{observation})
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
	if !validKey(observation.Constituent) || !validKey(observation.Invocation) || !validRunLogTarget(observation.Target) || !validKey(observation.TargetID) || !validKey(observation.Kind) || !utf8.ValidString(observation.Text) {
		return false
	}
	return (observation.Name == "" || validKey(observation.Name)) && (observation.Status == "" || validKey(observation.Status))
}

func (s *Store) appendRunLogBatch(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string, observations []RunLogPublicObservation) (RunLogBatch, error) {
	prepared, err := prepareRunLogBatch(run, dispatch, observations)
	if err != nil {
		return RunLogBatch{}, err
	}
	prepared.evidence.Lane = lane
	var publish bool
	err = s.transactionAfterCommit(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		batch, inserted, err := appendRunLogBatchTx(ctx, tx, prepared)
		prepared.batch, publish = batch, inserted
		return err
	}, func() {
		if publish {
			s.publishRunLogLocked(prepared.batch)
		}
	})
	if err != nil {
		return RunLogBatch{}, err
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
	prepared.batch.Sequence = evidence.Sequence
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_run_log_observations(sequence,dispatch,target,target_id,constituents,payload,payload_bytes) VALUES(?,?,?,?,?,?,?)`, evidence.Sequence, prepared.batch.Dispatch, prepared.batch.Target, prepared.batch.TargetID, prepared.constituents, prepared.payload, len(prepared.payload))
	return prepared.batch, err == nil, err
}

func sameRunLogBatch(a, b RunLogBatch) bool {
	return a.Run == b.Run && a.Dispatch == b.Dispatch && a.Target == b.Target && a.TargetID == b.TargetID && slices.Equal(a.Constituents, b.Constituents) && slices.EqualFunc(a.Observations, b.Observations, func(x, y RunLogPublicObservation) bool { return x == y })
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
	err := tx.QueryRowContext(ctx, `SELECT o.dispatch,o.target,o.target_id,o.constituents,o.payload,o.payload_bytes,e.kind,e.digest,r.project FROM studio_run_log_observations o JOIN studio_run_evidence e ON e.sequence=o.sequence JOIN studio_runs r ON r.run_id=e.run_id WHERE o.sequence=? AND e.run_id=?`, batch.Sequence, batch.Run).Scan(&batch.Dispatch, &batch.Target, &batch.TargetID, &stored.constituents, &stored.payload, &batch.bytes, &stored.kind, &stored.digest, &batch.project)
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
	var out []RunLogBatch
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT o.sequence FROM studio_run_log_observations o JOIN studio_run_evidence e ON e.sequence=o.sequence WHERE e.run_id=? AND o.sequence>? AND o.sequence<=? ORDER BY o.sequence`, run, after, through)
		if err != nil {
			return err
		}
		defer rows.Close()
		var sequences []int64
		for rows.Next() {
			var sequence int64
			if err := rows.Scan(&sequence); err != nil {
				return err
			}
			sequences = append(sequences, sequence)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		used := 0
		for _, sequence := range sequences {
			batch, found, err := readRunLogBatchTx(ctx, tx, run, sequence)
			if err != nil || !found {
				return errors.Join(ErrConflict, err)
			}
			if len(out) != 0 && used+batch.bytes > budget {
				break
			}
			out, used = append(out, batch), used+batch.bytes
		}
		return nil
	})
	return out, err
}
