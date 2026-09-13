package studio

import (
	"encoding/json"
	"strings"
)

// Preserve the Crew-defined top-level proposal intact inside the loop's result
// envelope. Bridge validates its Role shape and exact Flow source before settling
// an accepted proposal; this payload never becomes a repair command or grant.
func decodeRoleSubmission(raw []byte, contract string) (*LoopOutput, error) {
	var output LoopOutput
	if contract != "repair_proposal" {
		if err := strictNativeJSON(raw, &output); err != nil {
			return nil, err
		}
		return &output, nil
	}
	canonical, err := canonicalJSONObject(raw)
	if err != nil {
		return nil, err
	}
	var header struct{ Contract, Summary string }
	if json.Unmarshal(canonical, &header) != nil {
		return nil, ErrConflict
	}
	output.Contract, output.Summary, output.Submission = header.Contract, header.Summary, canonical
	return &output, nil
}

func validateRepairSubmission(o *LoopOutput) error {
	if len(o.Submission) == 0 || len(o.Submission) > 1<<20 {
		return ErrConflict
	}
	var fields map[string]json.RawMessage
	if strictNativeJSON(o.Submission, &fields) != nil || len(fields) != 12 {
		return ErrConflict
	}
	for _, name := range []string{"contract", "summary", "source_notification", "target", "head", "implementation", "evidence_reference", "effect_state", "action", "rationale"} {
		var value string
		if json.Unmarshal(fields[name], &value) != nil || strings.TrimSpace(value) == "" {
			return ErrConflict
		}
	}
	var header struct {
		Contract, Summary string
		Revision          uint64   `json:"expected_revision"`
		Bases             []string `json:"merge_bases"`
	}
	if json.Unmarshal(o.Submission, &header) != nil || header.Contract != o.Contract || header.Summary != o.Summary || header.Revision == 0 || len(header.Bases) == 0 {
		return ErrConflict
	}
	return nil
}
