package studio

import "encoding/json"

var investigationEnvelopeSchema = []submissionField{
	{"contract", "repair_proposal"}, {"summary", "non-empty string"},
	{"action", "continue_work, observe, user_decision, or conflict-only abandon"}, {"investigation", "investigation proposal object"},
}

var investigationProposalSchema = []submissionField{
	{"Source", "non-empty string"}, {"ResultDigest", "source result digest"},
	{"ExpectedWorkflowRun", "non-empty string"}, {"Guidance", "non-empty string"},
	{"ResumeCondition", "exact input predicate object"}, {"Evidence", "non-empty array of artifact IDs"},
}

var prerequisiteInvestigationSchema = []submissionField{
	{"Source", "non-empty string"}, {"ResultDigest", "source result digest"},
	{"ExpectedWorkflowRun", "non-empty string"}, {"Guidance", "non-empty string"},
	{"Evidence", "non-empty array of artifact IDs"}, {"Prerequisite", "prerequisite plan object"},
}

var conflictInvestigationSchema = []submissionField{
	{"Source", "non-empty string"}, {"ResultDigest", "source result digest"},
	{"ExpectedWorkflowRun", "non-empty string"}, {"Guidance", "non-empty string"},
	{"Evidence", "non-empty array of artifact IDs"}, {"Conflict", "conflict repair plan object"},
}

var investigationConflictSchema = []submissionField{{"Action", "reprepare, original_implementer_resume, isolated_fixer, or abandon"}}

var investigationPrerequisiteSchema = []submissionField{
	{"Reason", "non-empty string"}, {"Work", "non-empty string"}, {"Result", "non-empty string"},
	{"Role", "non-empty string"}, {"Input", "non-empty string"}, {"Output", "non-empty string"},
}

func validateInvestigationSubmission(o *LoopOutput, fields map[string]json.RawMessage) error {
	if err := validateSubmissionFields(fields, "$", investigationEnvelopeSchema); err != nil {
		return err
	}
	if err := validateInvestigationAction(fields["action"]); err != nil {
		return err
	}
	m, domain, err := investigationSubmissionBody(fields["investigation"])
	if err != nil {
		return err
	}
	var action string
	_ = json.Unmarshal(fields["action"], &action)
	if !investigationDomainActionMatches(action, domain, m["Conflict"]) {
		return invalidSubmission("$.action", "continue_work, or abandon with matching conflict plan", "action does not match investigation domain plan")
	}
	if raw, ok := m["FreshPerspective"]; ok {
		var fresh bool
		if string(raw) == "null" || json.Unmarshal(raw, &fresh) != nil || (fresh && action != "continue_work") {
			return invalidSubmission("$.investigation.FreshPerspective", "boolean advice on continue_work", "invalid perspective advice")
		}
	}
	if err = validateInvestigationCore(m); err != nil {
		return err
	}
	if domain == "prerequisite" {
		err = validateInvestigationPrerequisite(m["Prerequisite"])
	} else if domain == "conflict" {
		err = validateInvestigationConflict(m["Conflict"])
	} else {
		err = validateInvestigationCondition(m["ResumeCondition"])
	}
	if err != nil {
		return err
	}
	return validateMergeBases(m["Evidence"])
}

func validateInvestigationAction(raw json.RawMessage) error {
	var action string
	if json.Unmarshal(raw, &action) != nil || (action != "continue_work" && action != "observe" && action != "user_decision" && action != "abandon") {
		return invalidSubmission("$.action", "continue_work, observe, user_decision, or conflict-only abandon", "unsupported investigation action")
	}
	return nil
}

func investigationSubmissionBody(raw json.RawMessage) (map[string]json.RawMessage, string, error) {
	var m map[string]json.RawMessage
	if strictNativeJSON(raw, &m) != nil {
		return nil, "", invalidSubmission("$.investigation", "one object", "invalid investigation")
	}
	schema := investigationProposalSchema
	_, prerequisite := m["Prerequisite"]
	_, conflict := m["Conflict"]
	if prerequisite && conflict {
		return nil, "", invalidSubmission("$.investigation", "one domain plan", "multiple domain plans are unsupported")
	}
	domain := ""
	if prerequisite {
		schema = prerequisiteInvestigationSchema
		domain = "prerequisite"
	} else if conflict {
		schema = conflictInvestigationSchema
		domain = "conflict"
	}
	if _, ok := m["FreshPerspective"]; ok {
		schema = append(append([]submissionField(nil), schema...), submissionField{"FreshPerspective", "boolean"})
	}
	if err := validateSubmissionFields(m, "$.investigation", schema); err != nil {
		return nil, "", err
	}
	return m, domain, nil
}

func validateInvestigationCore(m map[string]json.RawMessage) error {
	for _, name := range []string{"Source", "Guidance", "ExpectedWorkflowRun"} {
		var value string
		if json.Unmarshal(m[name], &value) != nil || len(value) == 0 {
			return invalidSubmission("$.investigation."+name, "non-empty string", "invalid investigation field")
		}
	}
	return validateInvestigationDigest(m["ResultDigest"], "$.investigation.ResultDigest")
}

func validateInvestigationPrerequisite(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if strictNativeJSON(raw, &fields) != nil {
		return invalidSubmission("$.investigation.Prerequisite", "one prerequisite plan object", "invalid prerequisite plan")
	}
	if err := validateSubmissionFields(fields, "$.investigation.Prerequisite", investigationPrerequisiteSchema); err != nil {
		return err
	}
	for _, field := range investigationPrerequisiteSchema {
		var value string
		if json.Unmarshal(fields[field.Name], &value) != nil || value == "" {
			return invalidSubmission("$.investigation.Prerequisite."+field.Name, field.Expected, "invalid prerequisite plan field")
		}
	}
	return nil
}

func validateInvestigationConflict(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if strictNativeJSON(raw, &fields) != nil {
		return invalidSubmission("$.investigation.Conflict", "one conflict repair plan object", "invalid conflict plan")
	}
	if err := validateSubmissionFields(fields, "$.investigation.Conflict", investigationConflictSchema); err != nil {
		return err
	}
	var action string
	if json.Unmarshal(fields["Action"], &action) != nil || action != "reprepare" && action != "original_implementer_resume" && action != "isolated_fixer" && action != "abandon" {
		return invalidSubmission("$.investigation.Conflict.Action", investigationConflictSchema[0].Expected, "unsupported conflict repair action")
	}
	return nil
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

func investigationDomainActionMatches(action, domain string, raw json.RawMessage) bool {
	var conflict struct{ Action string }
	if domain == "conflict" {
		if json.Unmarshal(raw, &conflict) != nil {
			return false
		}
		if action == "abandon" {
			return conflict.Action == "abandon"
		}
		return action == "continue_work" && conflict.Action != "abandon"
	}
	if action == "abandon" {
		return false
	}
	return domain == "" || action == "continue_work"
}
