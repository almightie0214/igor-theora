package bridge

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Translate the authenticated Flow claim and fixed material without either
// lifecycle owner importing the other's package or rebuilding its identities.
func studioClaimRequest(q flow.ExecutionRequest, material flow.ClaimMaterial) (request studio.NodeRunRequest, err error) {
	raw, err := json.Marshal(q)
	if err != nil {
		return request, err
	}
	if err = json.Unmarshal(raw, &request); err != nil {
		return request, err
	}
	raw, err = json.Marshal(material)
	if err != nil {
		return request, err
	}
	request.Material = &studio.TaskMaterial{}
	err = json.Unmarshal(raw, request.Material)
	return
}
