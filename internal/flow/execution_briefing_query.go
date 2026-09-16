package flow

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
)

type briefingInputTarget struct {
	run, port string
	binding   ArtifactBinding
}

func loadExecutionBriefingArtifacts(ctx context.Context, tx *sql.Tx, project ProjectKey, current map[string]bool, runs []RunHistory) error {
	inputs, indexes, err := briefingArtifactTargets(runs, current)
	if err != nil || len(current) == 0 {
		return err
	}
	inputIDs := make([]string, 0, len(inputs))
	for id := range inputs {
		inputIDs = append(inputIDs, id)
	}
	slices.Sort(inputIDs)
	runIDs := sortedStringKeys(current)
	rows, err := queryExecutionBriefingArtifacts(ctx, tx, project, runIDs, inputIDs)
	if err != nil {
		return err
	}
	defer rows.Close()
	foundInputs := make(map[string]bool, len(inputIDs))
	for rows.Next() {
		var id, kind, producer, port string
		var digest, payload []byte
		if err := rows.Scan(&id, &kind, &digest, &payload, &producer, &port); err != nil {
			return err
		}
		actual := sha256.Sum256(payload)
		if !equalDigest(digest, actual) {
			return &IntegrityError{Detail: "Artifact digest mismatch"}
		}
		artifact := ClaimArtifact{Binding: ArtifactBinding{Project: project, ID: id, ProducerRun: producer, Type: kind}, Digest: actual, Payload: payload}
		for _, target := range inputs[id] {
			if target.binding != artifact.Binding {
				return ErrStaleRun
			}
			runs[indexes[target.run]].Inputs = append(runs[indexes[target.run]].Inputs, executionArtifactReference("input:"+target.port, artifact))
			foundInputs[id] = true
		}
		if current[producer] {
			runs[indexes[producer]].Artifacts = append(runs[indexes[producer]].Artifacts, executionArtifactReference("artifact:"+port, artifact))
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range inputIDs {
		if !foundInputs[id] {
			return sql.ErrNoRows
		}
	}
	for run := range current {
		item := &runs[indexes[run]]
		slices.SortFunc(item.Inputs, func(a, b ExecutionEvidenceReference) int { return cmp.Compare(a.Kind, b.Kind) })
		slices.SortFunc(item.Artifacts, func(a, b ExecutionEvidenceReference) int { return cmp.Compare(a.Kind, b.Kind) })
	}
	return nil
}

func queryExecutionBriefingArtifacts(ctx context.Context, tx *sql.Tx, project ProjectKey, runIDs, inputIDs []string) (*sql.Rows, error) {
	query := `SELECT id,content_type,digest,payload,producer_run_id,output_port FROM flow_artifacts WHERE project=? AND (producer_run_id IN (` + placeholders(len(runIDs)) + `)`
	args := []any{project}
	for _, id := range runIDs {
		args = append(args, id)
	}
	if len(inputIDs) > 0 {
		query += ` OR id IN (` + placeholders(len(inputIDs)) + `)`
		for _, id := range inputIDs {
			args = append(args, id)
		}
	}
	query += `) ORDER BY producer_run_id,output_port,id`
	return tx.QueryContext(ctx, query, args...)
}

func briefingArtifactTargets(runs []RunHistory, current map[string]bool) (map[string][]briefingInputTarget, map[string]int, error) {
	inputs := make(map[string][]briefingInputTarget)
	indexes := make(map[string]int, len(runs))
	for i := range runs {
		indexes[runs[i].Run] = i
		if !current[runs[i].Run] {
			continue
		}
		var bindings map[string]ArtifactBinding
		if err := json.Unmarshal(runs[i].fixedInputs, &bindings); err != nil {
			return nil, nil, err
		}
		for port, binding := range bindings {
			inputs[binding.ID] = append(inputs[binding.ID], briefingInputTarget{runs[i].Run, port, binding})
		}
	}
	return inputs, indexes, nil
}

func loadExecutionBriefingLineage(ctx context.Context, tx *sql.Tx, project ProjectKey, current map[string]bool, runs []RunHistory) error {
	if len(current) == 0 {
		return nil
	}
	ids := sortedStringKeys(current)
	query := `SELECT run_id,evidence FROM flow_events WHERE project=? AND run_id IN (` + placeholders(len(ids)) + `) AND command_id IS NOT NULL ORDER BY sequence`
	args := []any{project}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	indexes := make(map[string]int, len(runs))
	for i := range runs {
		indexes[runs[i].Run] = i
	}
	seen := make(map[string]bool)
	for rows.Next() {
		var run string
		var raw []byte
		if err := rows.Scan(&run, &raw); err != nil {
			return err
		}
		if seen[run] {
			continue
		}
		var receipt ClaimReceipt
		if json.Unmarshal(raw, &receipt) == nil && receipt.Request != nil && receipt.Request.RunID == run {
			q := receipt.Request
			runs[indexes[run]].Lineage = RunExecutionLineage{ContinuationRun: q.ContinuationRun, ReplacedRuns: slices.Clone(q.ReplacedRuns), BudgetReference: q.BudgetReference}
			seen[run] = true
		}
	}
	return rows.Err()
}

func sortedStringKeys(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	slices.Sort(out)
	return out
}

func placeholders(count int) string { return strings.TrimSuffix(strings.Repeat("?,", count), ",") }
