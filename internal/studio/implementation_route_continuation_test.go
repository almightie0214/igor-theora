package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
)

func TestRouteChangeContinuationRequiresNoSendAndSameAuthority(t *testing.T) {
	for _, mode := range []string{"route-only", "prior-work", "tool-change"} {
		t.Run(mode, func(t *testing.T) {
			s, _, old, terminal := fixFixture(t, "original_implementer_resume")
			if mode != "prior-work" {
				terminal.Outcome = "account_unavailable"
				raw, _ := json.Marshal(terminal)
				if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, old.ID); err != nil {
					t.Fatal(err)
				}
			}
			var material map[string]any
			if err := json.Unmarshal(old.Admission.Crew, &material); err != nil {
				t.Fatal(err)
			}
			material["ConfigRevision"] = material["ConfigRevision"].(float64) + 1
			material["Route"].(map[string]any)["Model"] = "replacement-model"
			if mode == "tool-change" {
				material["Tools"] = []string{"other-tool"}
			}
			raw, _ := json.Marshal(material)
			changed, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
			if err != nil {
				t.Fatal(err)
			}
			q := *old.Admission.Origin.NodeRun
			q.RunID, q.ContinuationRun = "changed-route", q.RunID
			q.Checkpoint, _ = json.Marshal(terminal.Progress)
			command := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginNodeRun, NodeRun: &q}, Crew: changed, Execution: old.Admission.Execution, ContextView: old.Admission.ContextView, Budget: old.Admission.Budget}
			next, err := s.AdmitWorkContinuation(context.Background(), command)
			if mode == "route-only" {
				if err != nil || next.ID == old.ID || next.Admission.CrewDigest != changed.digest || next.Admission.Budget.PreviousRun != old.ID {
					t.Fatal("route-only replacement lost work or budget", next, err)
				}
			} else if !errors.Is(err, ErrConflict) {
				t.Fatal("unproven Crew change entered continuation", mode, err)
			}
		})
	}
}

func TestPortableWorkHistoryRebuildsRetrievalForCurrentRun(t *testing.T) {
	content := []InvocationContent{
		{ID: "task", Kind: "text", Role: "user", Text: "continue work"},
		{ID: "retrieval", Kind: InvocationContentRetrieval, Role: "user", Text: "stale projection"},
	}
	got := portableWorkHistory(content)
	if len(got) != 1 || got[0].ID != "task" {
		t.Fatal(got)
	}
}
