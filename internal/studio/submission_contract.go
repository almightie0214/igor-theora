package studio

// submissionContract describes current successful worker output, independently
// of historical recovery evidence. It is not the full admitted Role schema:
// roleSubmissionSchema permits fields which are not required on every output.
// The same value is worker guidance and part of the supervisor's Work digest.
type submissionContract struct {
	Contract                string
	RequiredFields          [3]string
	OptionalFields          [1]string
	ExcludedInventoryFields [2]string
	Procedure               string
}

func currentSubmissionContract(contract string) *submissionContract {
	if contract != "implementation_result" && contract != "revised_artifact" {
		return nil
	}
	return &submissionContract{
		Contract: contract, RequiredFields: [3]string{"contract", "summary", "submitted_paths"},
		OptionalFields:          [1]string{"excluded_inventory"},
		ExcludedInventoryFields: [2]string{excludedInventorySchema[0].Name, excludedInventorySchema[1].Name},
		Procedure: "Submit one JSON object with the admitted contract, a nonempty summary and submitted_paths covering every tracked change/deletion and nonignored new source (an explicit empty array for no changes). " +
			"Retain all other admitted result requirements: an assignment requiring finding verification still needs exactly one applied or rejected disposition with evidence per admitted finding in dispositions. " +
			"Inspect normal private Git status; do not omit required source. If excluded_inventory is not yet known, submit the otherwise complete result without it: Studio validates the current workspace and returns a durable correction with the current opaque count/digest when ignored entries exist. " +
			"After normal private Git inspection (git status --ignored and git check-ignore), resubmit the corrected JSON object with that exact excluded_inventory. A changed inventory requires a new correction. Required ignored source must first be made nonignored through workspace ignore/source rules; never force-add or disclose ignored names/bytes, and preserve excluded material. " +
			"The acknowledgment binds the ignored path/kind inventory, not its contents, and does not prove semantic completeness. Current owner validation, effect settlement and exact candidate seal/capture, Gate and Review remain required. " +
			"These current rules apply without a recovery proof or worker ContextView. " +
			"If work cannot continue, use the admitted common stop without success scope or acknowledgment. This describes the assessed worker output; a supervisor retains its own token_assessment output and no Tools.",
	}
}
