package studio

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

const submissionContractContextPrefix = "protected-context-submission-contract-"

// Protected worker context is assembled together at both initial composition
// and new-call preparation, preserving the admitted work and provenance.
func protectWorkerContext(request *InvocationRequest, manifest RunManifest, active *ActiveWork) error {
	if err := appendPublicCommentaryContext(request); err != nil {
		return err
	}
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
	guidance := currentSubmissionContract(request.OutputContract)
	if guidance == nil {
		return nil
	}
	var recovery *SubmissionRecoveryEvidence
	if work := manifest.Admission.Origin.WorkExecution; work != nil {
		recovery = work.SubmissionRecovery
	}
	explanation := ""
	if recovery != nil {
		explanation = submissionRecoveryExplanation
	}
	raw, err := json.Marshal(struct {
		SubmissionContract            *submissionContract
		SubmissionRecovery            *SubmissionRecoveryEvidence `json:",omitempty"`
		SubmissionRecoveryExplanation string                      `json:",omitempty"`
	}{guidance, recovery, explanation})
	if err != nil {
		return err
	}
	id := submissionContractContextPrefix + string(manifest.ID)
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

// Only new calls may refresh an owner-produced projection retained verbatim
// from the authenticated ContextHead. The saved invocation remains immutable,
// and caller-supplied collisions still fail the normal append check.
func refreshSubmissionContractContext(request *InvocationRequest, manifest RunManifest, previous InvocationRequest) error {
	if request.ID == previous.ID || currentSubmissionContract(request.OutputContract) == nil {
		return nil
	}
	current := InvocationRequest{OutputContract: request.OutputContract}
	if err := appendSubmissionContractContext(&current, manifest); err != nil {
		return err
	}
	content := make([]InvocationContent, 0, len(request.Content))
	for _, item := range request.Content {
		if !strings.HasPrefix(item.ID, submissionContractContextPrefix) || reflect.DeepEqual(item, current.Content[0]) {
			content = append(content, item)
			continue
		}
		if !slices.ContainsFunc(previous.Content, func(old InvocationContent) bool { return reflect.DeepEqual(old, item) }) {
			return ErrConflict
		}
		if item.ID == current.Content[0].ID {
			content = append(content, current.Content[0])
		}
	}
	request.Content = content
	return nil
}
