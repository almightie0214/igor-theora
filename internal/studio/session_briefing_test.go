package studio

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestSessionBriefingIgnoresAttemptMetadata(t *testing.T) {
	_, store := openJournal(t, filepath.Join(t.TempDir(), "briefing.sqlite"))
	before, err := admissionSnapshot(manifestFixture(t, store))
	if err != nil {
		t.Fatal(err)
	}
	after := before
	origin := *before.Origin.WorkExecution
	origin.RunID, origin.ClaimToken, origin.Epoch = "new-attempt", "new-claim", origin.Epoch+1
	after.Origin.WorkExecution = &origin
	if raw, err := sessionWorkDelta(before, after); err != nil || len(raw) != 0 {
		t.Fatal("resumption metadata injected another briefing", string(raw), err)
	}
	material := *origin.Material
	material.TaskObjective = "produce JSON"
	origin.Material = &material
	raw, err := sessionWorkDelta(before, after)
	var delta map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &delta) != nil || len(delta) != 1 || string(delta["task"]) != `"produce JSON"` {
		t.Fatal("actual correction was omitted or duplicated unrelated context", string(raw), err)
	}
}

func TestSessionInputDeltaKeepsProvenanceAndRemoval(t *testing.T) {
	before := map[string]InputMaterial{"changed": {Digest: [32]byte{1}, Sources: []string{"old"}}, "removed": {Digest: [32]byte{2}}}
	after := map[string]InputMaterial{"changed": {Digest: [32]byte{1}, Sources: []string{"new"}}}
	projected := map[string]json.RawMessage{"changed": json.RawMessage(`{"Source":"new"}`)}
	inputs, removed := sessionInputDelta(before, after, projected)
	if len(inputs) != 1 || len(removed) != 1 || removed[0] != "removed" || string(inputs["changed"]) != string(projected["changed"]) {
		t.Fatal("changed provenance or removal disappeared", inputs, removed)
	}
}
