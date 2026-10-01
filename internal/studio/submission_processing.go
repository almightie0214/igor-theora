package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	SubmissionCodeInvalid               = "invalid_role_submission"
	SubmissionCodeFindingCoverage       = "invalid_finding_coverage"
	SubmissionCodeProcessingUncommitted = "submission_processing_uncommitted"
	EvidenceSubmissionProcessing        = EvidenceKind("submission_processing")
)

type SubmissionIssue struct {
	Path     string `json:"path"`
	Expected string `json:"expected"`
	Reason   string `json:"reason"`
}

type SubmissionProcessingResult struct {
	Stage          string            `json:"stage"`
	Code           string            `json:"code"`
	Message        string            `json:"message"`
	Dispatch       string            `json:"dispatch"`
	Invocation     string            `json:"invocation"`
	Contract       string            `json:"contract"`
	Response       string            `json:"response"`
	ResponseDigest string            `json:"response_digest"`
	Correctable    bool              `json:"correctable"`
	NextAction     string            `json:"next_action"`
	Issues         []SubmissionIssue `json:"issues"`
}

type submissionValidationError struct {
	Code   string
	Issues []SubmissionIssue
}

type submissionField struct {
	Name, Expected string
}

var roleSubmissionSchema = []submissionField{
	{"submitted_paths", "explicit submitted source paths"}, {"excluded_inventory", "opaque ignored inventory acknowledgment"},
	{"stop", "work stop object"}, {"contract", "non-empty string"}, {"summary", "non-empty string"},
	{"verdict", "Role verdict"}, {"findings", "Reviewer findings array"}, {"reference", "Artifact reference"},
	{"dispositions", "finding dispositions array"}, {"submission", "repair proposal object"},
	{"learning_decisions", "per-candidate learning decisions array"},
	{"claims", "optional semantic handoff claims"}, {"unverified", "optional semantic handoff limits"},
}

func (e *submissionValidationError) Error() string { return e.Code }

func invalidSubmission(path, expected, reason string) error {
	return &submissionValidationError{Code: SubmissionCodeInvalid, Issues: []SubmissionIssue{{Path: path, Expected: expected, Reason: reason}}}
}

func validateSubmissionFields(fields map[string]json.RawMessage, path string, schema []submissionField) error {
	expected := make(map[string]bool, len(schema))
	names := make([]string, 0, len(schema))
	for _, field := range schema {
		expected[field.Name] = true
		names = append(names, field.Name)
		if _, ok := fields[field.Name]; !ok {
			return invalidSubmission(path+"."+field.Name, field.Expected, "field is required")
		}
	}
	for name := range fields {
		if !expected[name] {
			return invalidSubmission(path+"."+name, "only "+strings.Join(names, ", "), "unknown field")
		}
	}
	return nil
}

func submissionTypeError(err error, path string) error {
	if kind, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		if kind.Field != "" {
			path += "." + kind.Field
		}
		return invalidSubmission(path, kind.Type.String(), "field has the wrong JSON type")
	}
	return invalidSubmission(path, "the admitted field type", "field has the wrong JSON type")
}

func findingCoverageError(reason string) error {
	return &submissionValidationError{Code: SubmissionCodeFindingCoverage, Issues: []SubmissionIssue{{Path: "$.dispositions", Expected: "exactly one applied or rejected disposition with evidence per admitted finding ID", Reason: reason}}}
}

func decodeSubmissionJSON(raw []byte, target any) error {
	canonical, fields, err := decodeSubmissionFields(raw, "$", true, roleSubmissionSchema)
	if err != nil {
		return err
	}
	return decodeCanonicalSubmissionJSON(canonical, fields, target)
}

var excludedInventorySchema = []submissionField{{"count", "nonnegative ignored inventory count"}, {"digest", "opaque inventory digest"}}

func decodeCanonicalSubmissionJSON(canonical []byte, fields map[string]json.RawMessage, target any) error {
	if inventory, ok := fields["excluded_inventory"]; ok {
		_, inventoryFields, err := decodeSubmissionFields(inventory, "$.excluded_inventory", true, excludedInventorySchema)
		if err != nil {
			return err
		}
		if err := validateSubmissionFields(inventoryFields, "$.excluded_inventory", excludedInventorySchema); err != nil {
			return err
		}
	}
	if stop, ok := fields["stop"]; ok {
		_, stopFields, err := decodeSubmissionFields(stop, "$.stop", true, workStopSchema)
		if err != nil {
			return err
		}
		if prerequisite, ok := stopFields["missing_prerequisite"]; ok {
			if _, _, err := decodeSubmissionFields(prerequisite, "$.stop.missing_prerequisite", true, missingPrerequisiteSchema); err != nil {
				return err
			}
		}
	}
	d := json.NewDecoder(bytes.NewReader(canonical))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		if kind, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
			path := "$"
			if kind.Field != "" {
				path += "." + kind.Field
			}
			return invalidSubmission(path, kind.Type.String(), "field has the wrong JSON type")
		}
		const prefix = "json: unknown field \""
		if name, ok := strings.CutPrefix(err.Error(), prefix); ok {
			name = strings.TrimSuffix(name, "\"")
			return invalidSubmission("$."+name, "a field defined by the admitted Role contract", "unknown field")
		}
		return invalidSubmission("$", "one JSON object matching the admitted Role contract", "invalid or duplicate JSON field")
	}
	return nil
}

func decodeSubmissionFields(raw []byte, path string, rejectUnknown bool, schemas ...[]submissionField) ([]byte, map[string]json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, nil, invalidSubmission(path, "one complete JSON object", "invalid JSON syntax")
	}
	canonical, err := canonicalJSONObject(raw)
	if err != nil {
		return nil, nil, invalidSubmission(path, "one complete JSON object", "invalid or duplicate JSON field")
	}
	return decodeCanonicalSubmissionFields(canonical, path, rejectUnknown, schemas...)
}

func decodeCanonicalSubmissionFields(canonical []byte, path string, rejectUnknown bool, schemas ...[]submissionField) ([]byte, map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(canonical, &fields) != nil {
		return nil, nil, invalidSubmission(path, "one complete JSON object", "invalid JSON object")
	}
	allowed := make(map[string]bool)
	for _, schema := range schemas {
		for _, field := range schema {
			allowed[field.Name] = true
		}
	}
	for name, value := range fields {
		if !allowed[name] {
			if rejectUnknown || caseFoldedSubmissionField(name, allowed) {
				return nil, nil, invalidSubmission(path+"."+name, "a field defined by the admitted Role contract", "unknown field")
			}
			continue
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, nil, invalidSubmission(path+"."+name, "a non-null field value", "field must not be null")
		}
	}
	return canonical, fields, nil
}

func caseFoldedSubmissionField(name string, allowed map[string]bool) bool {
	for expected := range allowed {
		if strings.EqualFold(name, expected) {
			return true
		}
	}
	return false
}

func submissionValidation(err error) *submissionValidationError {
	if validation, ok := errors.AsType[*submissionValidationError](err); ok {
		return validation
	}
	return &submissionValidationError{Code: SubmissionCodeInvalid, Issues: []SubmissionIssue{{Path: "$", Expected: "the admitted Role contract", Reason: "submission validation failed"}}}
}

func (s *Store) rejectRoleSubmission(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, invocation, contract string, cause error, turn InvocationTurn) (InvocationTurn, error) {
	result, err := s.recordSubmissionProcessing(ctx, lane, run, dispatch, invocation, contract, submissionValidation(cause))
	if err != nil {
		return turn, err
	}
	appendSubmissionCorrection(&turn, dispatch, result)
	return turn, nil
}

func appendSubmissionCorrection(turn *InvocationTurn, dispatch string, result SubmissionProcessingResult) {
	issues, _ := json.Marshal(roleCorrectionIssues(result.Contract, result.Issues))
	turn.Content = append(turn.Content, InvocationContent{ID: dispatch + "-submission-reject", Kind: "text", Role: "user", Text: fmt.Sprintf("Role submission rejected (%s). Correct and resubmit using the admitted %s contract. Preserve completed work, Tool effects, original evidence, and remaining budget. Issues: %s", result.Code, result.Contract, issues)})
}

func roleCorrectionIssues(contract string, issues []SubmissionIssue) []SubmissionIssue {
	out := append([]SubmissionIssue(nil), issues...)
	for i := range out {
		if out[i].Reason != "unknown field" {
			continue
		}
		path, expected := "$.<unknown>", "only fields defined by the admitted "+contract+" contract"
		switch {
		case strings.HasPrefix(out[i].Path, "$.findings["):
			path, expected = "$.findings[]", "only ID, Severity, Path, StartLine, EndLine, Summary, and Detail"
		case contract == "repair_proposal":
			expected = "only fields defined by the admitted repair proposal shape"
		}
		out[i] = SubmissionIssue{Path: path, Expected: expected, Reason: "object contains a field outside the admitted schema"}
	}
	return out
}

func (s *Store) recordSubmissionProcessing(ctx context.Context, lane LaneRef, run AgentRunID, dispatch, invocation, contract string, failure *submissionValidationError) (out SubmissionProcessingResult, err error) {
	prepared, err := prepareRunLogUpdate(run, dispatch, publicRunLogUpdate("record/"+dispatch+"/submission", invocation, "record", dispatch+"/submission", "submission_processing", "", string(failure.Code)))
	if err != nil {
		return SubmissionProcessingResult{}, err
	}
	var publication runLogCommit
	err = s.loopTransactionAfterCommit(ctx, func(tx *sql.Tx) error {
		return recordSubmissionProcessingTx(ctx, tx, lane, run, dispatch, invocation, contract, failure, prepared, &publication, &out)
	}, func() { publication.publishLocked(s) })
	err = submissionTransactionPersistenceError(err)
	if err != nil {
		return SubmissionProcessingResult{}, err
	}
	return out, nil
}

func recordSubmissionProcessingTx(ctx context.Context, tx *sql.Tx, lane LaneRef, run AgentRunID, dispatch, invocation, contract string, failure *submissionValidationError, prepared preparedRunLogBatch, publication *runLogCommit, out *SubmissionProcessingResult) error {
	if err := checkRun(ctx, tx, lane, run); err != nil {
		return err
	}
	if err := checkContextLoopFence(ctx, tx, run); err != nil {
		return err
	}
	responseDigestBytes, err := loadSubmissionResponseDigest(ctx, tx, run, dispatch)
	if err != nil {
		return err
	}
	response := "studio-response:" + dispatch + "/response"
	found, err := loadSubmissionProcessingTx(ctx, tx, dispatch, invocation, contract, response, responseDigestBytes, out)
	if err != nil || found {
		return err
	}
	return insertSubmissionProcessingTx(ctx, tx, lane, run, dispatch, invocation, contract, response, responseDigestBytes, failure, prepared, publication, out)
}

func loadSubmissionProcessingTx(ctx context.Context, tx *sql.Tx, dispatch, invocation, contract, response string, responseDigestBytes []byte, out *SubmissionProcessingResult) (bool, error) {
	var stored, storedDigest []byte
	err := tx.QueryRowContext(ctx, `SELECT evidence,digest FROM studio_http_responses WHERE dispatch=? AND record_id='submission-processing'`, dispatch).Scan(&stored, &storedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, submissionPersistenceError(err)
	}
	if !bytes.Equal(storedDigest, responseDigest(stored)) || json.Unmarshal(stored, out) != nil {
		return false, ErrConflict
	}
	if out.Dispatch != dispatch || out.Invocation != invocation || out.Contract != contract || out.Response != response || out.ResponseDigest != hex.EncodeToString(responseDigestBytes) {
		return false, ErrConflict
	}
	return true, nil
}

func insertSubmissionProcessingTx(ctx context.Context, tx *sql.Tx, lane LaneRef, run AgentRunID, dispatch, invocation, contract, response string, responseDigestBytes []byte, failure *submissionValidationError, prepared preparedRunLogBatch, publication *runLogCommit, out *SubmissionProcessingResult) error {
	*out = SubmissionProcessingResult{Stage: "role_submission", Code: failure.Code, Message: "Role submission did not satisfy the admitted contract", Dispatch: dispatch, Invocation: invocation, Contract: contract, Response: response, ResponseDigest: hex.EncodeToString(responseDigestBytes), Correctable: true, NextAction: "correct_role_submission", Issues: append([]SubmissionIssue(nil), failure.Issues...)}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_http_responses(dispatch,record_id,sequence,kind,evidence,digest) SELECT ?,'submission-processing',COALESCE(MAX(sequence),0)+1,'submission_processing',?,? FROM studio_http_responses WHERE dispatch=?`, dispatch, raw, responseDigest(raw), dispatch); err != nil {
		return submissionPersistenceError(err)
	}
	_, err = appendEvidenceTx(ctx, tx, EvidenceCommand{Lane: lane, Run: run, Command: "submission-processing-" + dispatch, Kind: EvidenceSubmissionProcessing, Invocation: invocation, Reference: failure.Code, Digest: sha256.Sum256(raw)})
	if err != nil {
		return submissionPersistenceError(err)
	}
	return submissionPersistenceError(publication.appendPreparedTx(ctx, tx, prepared))
}

func loadSubmissionResponseDigest(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch string) ([]byte, error) {
	var digest []byte
	err := tx.QueryRowContext(ctx, `SELECT r.digest FROM studio_http_responses r JOIN studio_http_intents i USING(dispatch) WHERE i.run_id=? AND r.dispatch=? AND r.kind='response'`, run, dispatch).Scan(&digest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		err = submissionPersistenceError(err)
	}
	return digest, err
}

func submissionPersistenceError(err error) error {
	var boundary *transactionBoundaryError
	if errors.As(err, &boundary) {
		return &toolWaitError{Reasons: []string{SubmissionCodeProcessingUncommitted}, cause: err}
	}
	if err == nil || errors.Is(err, ErrConflict) {
		return err
	}
	return &toolWaitError{Reasons: []string{SubmissionCodeProcessingUncommitted}, cause: err}
}

func submissionTransactionPersistenceError(err error) error {
	var boundary *transactionBoundaryError
	if errors.As(err, &boundary) {
		return submissionPersistenceError(err)
	}
	return err
}

func submissionProcessing(source privateSource) (out SubmissionProcessingResult, found bool, err error) {
	if len(source.processing) == 0 {
		if len(source.processingDigest) != 0 {
			return out, false, ErrConflict
		}
		return out, false, nil
	}
	if !bytes.Equal(source.processingDigest, responseDigest(source.processing)) || json.Unmarshal(source.processing, &out) != nil || out.Dispatch != source.Dispatch || out.ResponseDigest != hex.EncodeToString(source.responseDigest) || !out.Correctable {
		return SubmissionProcessingResult{}, false, ErrConflict
	}
	return out, true, nil
}
