package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestRouteChangeContinuationPreservesSessionUnderCurrentAuthority(t *testing.T) {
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
			q := *old.Admission.Origin.WorkExecution
			q.RunID, q.ContinuationRun = "changed-route", q.RunID
			q.ContextSourceRun = q.ContinuationRun
			q.WorkspaceSourceRun, q.AccountingSourceRun = q.ContextSourceRun, q.ContextSourceRun
			q.Checkpoint, _ = json.Marshal(terminal.Progress)
			command := AdmissionCommand{Lane: old.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginWorkExecution, WorkExecution: &q}, Crew: changed, Execution: old.Admission.Execution, ContextView: old.Admission.ContextView, Budget: old.Admission.Budget}
			next, err := s.AdmitWorkContinuation(context.Background(), command)
			if err != nil || next.ID == old.ID || next.Admission.CrewDigest != changed.digest || next.Admission.Budget.PreviousRun != old.ID || next.Admission.Session != old.Admission.Session {
				t.Fatal("authorized configuration change lost Session or budget", next, err)
			}
		})
	}
}

func TestPortableWorkHistoryRetainsDeliveredRetrieval(t *testing.T) {
	content := []InvocationContent{
		{ID: "task", Kind: "text", Role: "user", Text: "continue work"},
		{ID: "retrieval", Kind: InvocationContentRetrieval, Role: "user", Text: "stale projection"},
	}
	got := portableWorkHistory(content)
	if len(got) != 2 || got[0].ID != "task" || got[1] != content[1] {
		t.Fatal(got)
	}
}
