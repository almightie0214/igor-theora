package studio

import "encoding/json"

var investigationEnvelopeSchema = []submissionField{
	{"contract", "repair_proposal"}, {"summary", "non-empty string"},
	{"action", "continue_work, observe, or user_decision"}, {"investigation", "investigation proposal object"},
}

var investigationProposalSchema = []submissionField{
	{"Source", "non-empty string"}, {"ResultDigest", "source result digest"},
	{"ExpectedRevision", "revision object"}, {"Guidance", "non-empty string"},
	{"ResumeCondition", "exact input predicate object"}, {"Evidence", "non-empty array of artifact IDs"},
}

func validateInvestigationSubmission(o *LoopOutput, fields map[string]json.RawMessage) error {
	if err := validateSubmissionFields(fields, "$", investigationEnvelopeSchema); err != nil {
		return err
	}
	var action string
	if json.Unmarshal(fields["action"], &action) != nil || (action != "continue_work" && action != "observe" && action != "user_decision") {
		return invalidSubmission("$.action", "continue_work, observe, or user_decision", "unsupported investigation action")
	}
	var m map[string]json.RawMessage
	if strictNativeJSON(fields["investigation"], &m) != nil {
		return invalidSubmission("$.investigation", "one object", "invalid investigation")
	}
	if err := validateSubmissionFields(m, "$.investigation", investigationProposalSchema); err != nil {
		return err
	}
	for _, name := range []string{"Source", "Guidance"} {
		var value string
		if json.Unmarshal(m[name], &value) != nil || len(value) == 0 {
			return invalidSubmission("$.investigation."+name, "non-empty string", "invalid investigation field")
		}
	}
	if err := validateInvestigationDigest(m["ResultDigest"], "$.investigation.ResultDigest"); err != nil {
		return err
	}
	if err := validateInvestigationCondition(m["ResumeCondition"]); err != nil {
		return err
	}
	if err := validateSubmissionRevision(m["ExpectedRevision"], "$.investigation.ExpectedRevision"); err != nil {
		return err
	}
	return validateMergeBases(m["Evidence"])
}

func validateInvestigationDigest(raw json.RawMessage, path string) error {
	var elements []int
	if json.Unmarshal(raw, &elements) != nil || len(elements) != 32 {
		return invalidSubmission(path, "32 byte integers", "invalid source digest")
	}
	nonzero := false
	for _, value := range elements {
		if value < 0 || value > 255 {
			return invalidSubmission(path, "32 byte integers", "invalid source digest")
		}
		nonzero = nonzero || value != 0
	}
	if !nonzero {
		return invalidSubmission(path, "nonzero digest", "missing source digest")
	}
	return nil
}

func validateInvestigationCondition(raw json.RawMessage) error {
	path := "$.investigation.ResumeCondition"
	var fields map[string]json.RawMessage
	if strictNativeJSON(raw, &fields) != nil {
		return invalidSubmission(path, "Input and Digest object", "unsupported resume predicate")
	}
	if err := validateSubmissionFields(fields, path, []submissionField{{"Input", "fixed input port"}, {"Digest", "exact input digest"}}); err != nil {
		return err
	}
	var input string
	if json.Unmarshal(fields["Input"], &input) != nil || input == "" {
		return invalidSubmission(path+".Input", "fixed input port", "missing input")
	}
	return validateInvestigationDigest(fields["Digest"], path+".Digest")
}
