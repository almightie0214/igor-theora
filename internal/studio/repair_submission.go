package studio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// Preserve the Crew-defined top-level proposal intact inside the loop's result
// envelope. Bridge validates its Role shape and exact Flow source before settling
// an accepted proposal; this payload never becomes a repair command or grant.
func decodeRoleSubmission(raw []byte, contract string) (*LoopOutput, error) {
	var output LoopOutput
	if contract != "repair_proposal" {
		canonical, _, err := decodeSubmissionFields(raw, "$", false)
		if err != nil {
			return nil, err
		}
		responseDigest := sha256.Sum256(canonical)
		core, claims, unverified, handoffDiagnostics, err := detachSemanticHandoff(canonical, contract)
		if err != nil {
			return nil, err
		}
		core, candidates, useRefs, decisions, diagnostics, err := detachLearningSidecars(core, contract, responseDigest)
		if err != nil {
			return nil, err
		}
		_, fields, err := decodeCanonicalSubmissionFields(core, "$", true, roleSubmissionSchema)
		if err != nil {
			return nil, err
		}
		if err := decodeCanonicalSubmissionJSON(core, fields, &output); err != nil {
			return nil, err
		}
		output.LearningCandidates, output.LearningUseRefs, output.LearningDecisions, output.LearningDiagnostics = candidates, useRefs, decisions, diagnostics
		output.Claims, output.Unverified, output.HandoffDiagnostics = claims, unverified, handoffDiagnostics
		return &output, nil
	}
	canonical, _, err := decodeSubmissionFields(raw, "$", false, roleSubmissionSchema, repairProposalSchema, investigationEnvelopeSchema)
	if err != nil {
		return nil, err
	}
	var header struct {
		Contract, Summary string
		Stop              json.RawMessage
	}
	if json.Unmarshal(canonical, &header) != nil {
		return nil, invalidSubmission("$", "one complete JSON object", "invalid JSON object")
	}
	if len(header.Stop) != 0 {
		if err := decodeSubmissionJSON(canonical, &output); err != nil {
			return nil, err
		}
		return &output, nil
	}
	output.Contract, output.Summary, output.Submission = header.Contract, header.Summary, canonical
	return &output, nil
}

func validateRepairSubmission(o *LoopOutput) error {
	if len(o.Submission) == 0 || len(o.Submission) > 1<<20 {
		return invalidSubmission("$", "repair proposal no larger than 1 MiB", "proposal is missing or too large")
	}
	var fields map[string]json.RawMessage
	if strictNativeJSON(o.Submission, &fields) != nil {
		return invalidSubmission("$", "one complete repair proposal JSON object", "proposal is invalid or has duplicate fields")
	}
	if _, ok := fields["investigation"]; ok {
		return validateInvestigationSubmission(o, fields)
	}
	if err := validateSubmissionFields(fields, "$", repairProposalSchema); err != nil {
		return err
	}
	values, err := validateRepairStrings(fields)
	if err != nil {
		return err
	}
	if err := validateRepairEnvelope(o, values); err != nil {
		return err
	}
	if err := validateRepairRevision(fields["expected_revision"]); err != nil {
		return err
	}
	return validateMergeBases(fields["merge_bases"])
}

func validateRepairStrings(fields map[string]json.RawMessage) (map[string]string, error) {
	values := make(map[string]string, 10)
	for _, field := range repairProposalSchema {
		if field.Name == "expected_revision" || field.Name == "merge_bases" {
			continue
		}
		var value string
		if json.Unmarshal(fields[field.Name], &value) != nil {
			return nil, invalidSubmission("$."+field.Name, field.Expected, "field has the wrong JSON type")
		}
		if strings.TrimSpace(value) == "" {
			return nil, invalidSubmission("$."+field.Name, field.Expected, "field must not be blank")
		}
		values[field.Name] = value
	}
	return values, nil
}

func validateRepairEnvelope(o *LoopOutput, values map[string]string) error {
	if values["contract"] != o.Contract {
		return invalidSubmission("$.contract", o.Contract, "contract does not match the admitted Role")
	}
	if values["summary"] != o.Summary {
		return invalidSubmission("$.summary", "the preserved envelope summary", "summary does not match the proposal envelope")
	}
	if !validRepairAction(values["action"]) {
		return invalidSubmission("$.action", "reprepare, original_implementer_resume, isolated_fixer, park, or user_decision", "unsupported repair action")
	}
	return nil
}

func validateRepairRevision(raw json.RawMessage) error {
	var revision uint64
	if json.Unmarshal(raw, &revision) != nil {
		return invalidSubmission("$.expected_revision", "positive integer", "field has the wrong JSON type")
	}
	if revision == 0 {
		return invalidSubmission("$.expected_revision", "positive integer", "source revision must be greater than zero")
	}
	return nil
}

var repairProposalSchema = []submissionField{
	{"contract", "repair_proposal"}, {"summary", "non-empty string"}, {"source_notification", "non-empty string"},
	{"expected_revision", "positive integer"}, {"target", "non-empty string"}, {"head", "non-empty string"},
	{"implementation", "non-empty string"}, {"merge_bases", "non-empty array of unique non-empty strings"},
	{"evidence_reference", "non-empty string"}, {"effect_state", "non-empty string"},
	{"action", "supported repair action"}, {"rationale", "non-empty string"},
}

var prerequisiteRevisionSchema = []submissionField{
	{"ID", "non-empty string"}, {"Revision", "positive integer"}, {"ContentDigest", "array of exactly 32 byte integers with at least one non-zero value"},
}

func validRepairAction(action string) bool {
	switch action {
	case "reprepare", "original_implementer_resume", "isolated_fixer", "park", "user_decision":
		return true
	default:
		return false
	}
}

func validateMergeBases(raw json.RawMessage) error {
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return invalidSubmission("$.merge_bases", "non-empty array of unique non-empty strings", "field has the wrong JSON type")
	}
	if len(values) == 0 {
		return invalidSubmission("$.merge_bases", "non-empty array of unique non-empty strings", "merge-base lineage is required")
	}
	seen := make(map[string]bool, len(values))
	for i, raw := range values {
		var value string
		if json.Unmarshal(raw, &value) != nil || strings.TrimSpace(value) == "" {
			return invalidSubmission(fmt.Sprintf("$.merge_bases[%d]", i), "non-empty string", "merge base has the wrong type or is blank")
		}
		if strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return invalidSubmission(fmt.Sprintf("$.merge_bases[%d]", i), "string without whitespace or control characters", "merge base is not a valid identity")
		}
		if seen[value] {
			return invalidSubmission("$.merge_bases", "array of unique non-empty strings", "merge base is duplicated")
		}
		seen[value] = true
	}
	return nil
}

func validateSubmissionRevision(raw json.RawMessage, path string) error {
	var revision map[string]json.RawMessage
	if strictNativeJSON(raw, &revision) != nil {
		return invalidSubmission(path, "revision object", "field has the wrong JSON type or duplicate fields")
	}
	if err := validateSubmissionFields(revision, path, prerequisiteRevisionSchema); err != nil {
		return err
	}
	var id string
	if json.Unmarshal(revision["ID"], &id) != nil || id == "" {
		return invalidSubmission(path+".ID", "non-empty string", "revision ID has the wrong type or is empty")
	}
	var number uint64
	if json.Unmarshal(revision["Revision"], &number) != nil {
		return invalidSubmission(path+".Revision", "positive integer", "field has the wrong JSON type")
	}
	if number == 0 {
		return invalidSubmission(path+".Revision", "positive integer", "revision must be greater than zero")
	}
	var digest []json.RawMessage
	if json.Unmarshal(revision["ContentDigest"], &digest) != nil || len(digest) != 32 {
		return invalidSubmission(path+".ContentDigest", "array of exactly 32 byte integers with at least one non-zero value", "content digest has the wrong shape")
	}
	nonzero := false
	for i, raw := range digest {
		var value uint8
		if json.Unmarshal(raw, &value) != nil {
			return invalidSubmission(fmt.Sprintf(path+".ContentDigest[%d]", i), "integer from 0 through 255", "digest byte has the wrong JSON type or range")
		}
		nonzero = nonzero || value != 0
	}
	if !nonzero {
		return invalidSubmission(path+".ContentDigest", "at least one non-zero byte", "content digest must not be zero")
	}
	return nil
}
