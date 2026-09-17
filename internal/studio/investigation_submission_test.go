package studio

import (
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestInvestigationConditionIsClosedOwnerPredicate(t *testing.T) {
	valid, _ := json.Marshal(map[string]any{"Input": "specification", "Digest": sha256.Sum256([]byte("input"))})
	if err := validateInvestigationCondition(valid); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`"tests passed"`, `{"Input":"specification","Digest":[1]}`, `{"Input":"specification","Digest":"AQ=="}`, `{"Input":"specification","Digest":[],"SQL":"select true"}`} {
		if err := validateInvestigationCondition([]byte(raw)); err == nil {
			t.Fatal("unsupported predicate admitted", raw)
		}
	}
}
