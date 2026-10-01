package studio

import "encoding/json"

// Protected worker context is assembled together at both initial composition
// and new-call preparation, preserving the admitted work and provenance.
func protectWorkerContext(request *InvocationRequest, manifest RunManifest, active *ActiveWork) error {
	if err := appendSubmissionContractContext(request, manifest); err != nil {
		return err
	}
	if err := protectActiveWork(request, active); err != nil {
		return err
	}
	appendContextTrail(request, active, manifestReviewerHandoff(manifest))
	return nil
}

// Current mechanical output rules accompany every implementation worker, even
// when its frozen Role contract or retained task base predates those rules.
// Recovery provenance remains admission metadata, never a readable input port.
func appendSubmissionContractContext(request *InvocationRequest, manifest RunManifest) error {
	if request.OutputContract != "implementation_result" && request.OutputContract != "revised_artifact" {
		return nil
	}
	guidance := struct {
		Contract                string
		RequiredFields          [3]string
		OptionalFields          [1]string
		ExcludedInventoryFields [2]string
		Procedure               string
	}{request.OutputContract, [3]string{"contract", "summary", "submitted_paths"}, [1]string{"excluded_inventory"}, [2]string{excludedInventorySchema[0].Name, excludedInventorySchema[1].Name},
		"Submit one JSON object with the admitted contract, a nonempty summary and submitted_paths covering every tracked change/deletion and nonignored new source (an explicit empty array for no changes). Retain all other admitted result requirements: a Review assignment requiring verification still needs exactly one applied or rejected disposition with evidence per admitted finding in dispositions. Inspect normal private Git status; do not omit required source. If excluded_inventory is not yet known, submit the otherwise complete result without it: Studio validates the current workspace and returns a durable correction with the current opaque count/digest when ignored entries exist. After normal private Git inspection (git status --ignored and git check-ignore), resubmit the corrected JSON object with that exact excluded_inventory. A changed inventory requires a new correction. Required ignored source must first be made nonignored through workspace ignore/source rules; never force-add or disclose ignored names/bytes, and preserve excluded material. The recovery marker is admission metadata, not an input source handle. Current owner validation, effect settlement and exact candidate gate/review remain required; the prior output is not accepted by this guidance. If work cannot continue, use the admitted common stop without success scope or acknowledgment."}
	var recovery *SubmissionRecoveryEvidence
	if work := manifest.Admission.Origin.WorkExecution; work != nil {
		recovery = work.SubmissionRecovery
	}
	raw, err := json.Marshal(struct {
		SubmissionContract any
		SubmissionRecovery *SubmissionRecoveryEvidence `json:",omitempty"`
	}{guidance, recovery})
	if err != nil {
		return err
	}
	id := "protected-context-submission-contract-" + string(manifest.ID)
	for _, item := range request.Content {
		if item.ID == id {
			if item.Kind != "text" || item.Role != "user" || item.Text != string(raw) {
				return ErrConflict
			}
			return nil
		}
	}
	request.Content = append(request.Content, InvocationContent{ID: id, Kind: "text", Role: "user", Text: string(raw)})
	return nil
}
