package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestConflictSubmittedReferenceRejectsMalformedEnvelope(t *testing.T) {
	ref, _ := json.Marshal(studio.ImplementationReference{Object: "object", Digest: [32]byte{1}})
	for _, reference := range []string{"", "artifact:source", "null", "{}", `{"Object":"object"}`, `{"Digest":[1]}`} {
		raw, _ := json.Marshal(studio.LoopOutput{Contract: "revised_artifact", Summary: "done", Reference: reference})
		if _, err := conflictSubmittedReference(flow.ArtifactOutput{Payload: raw, Digest: sha256.Sum256(raw)}); err == nil {
			t.Fatalf("accepted reference %q", reference)
		}
	}
	for _, contract := range []string{"implementation_result", "revised_artifact"} {
		raw, _ := json.Marshal(studio.LoopOutput{Contract: contract, Summary: "done", Reference: string(ref)})
		if _, err := conflictSubmittedReference(flow.ArtifactOutput{Payload: raw, Digest: sha256.Sum256(raw)}); err != nil {
			t.Fatal(err)
		}
		if _, err := conflictSubmittedReference(flow.ArtifactOutput{Payload: raw}); err == nil {
			t.Fatal("accepted changed transport digest")
		}
	}
	if _, err := conflictSubmittedReference(flow.ArtifactOutput{Payload: ref, Digest: sha256.Sum256(ref)}); err == nil {
		t.Fatal("accepted unwrapped reference")
	}
}
