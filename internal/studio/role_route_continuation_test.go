package studio

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestReviewerRouteContinuation(t *testing.T) {
	s, base := reviewerFixture(t)
	for _, scenario := range []string{"route-only", "authority-change", "other-stop", "unknown-effect", "unknown-usage", "packet-change"} {
		t.Run(scenario, func(t *testing.T) {
			c := base
			c.Request.WorkUnit, c.Request.RunID = "review-"+scenario, "review-run-"+scenario
			c.Request.Material = cloneTaskMaterial(c.Request.Material)
			c.Request.Material.WorkUnit, _ = json.Marshal(struct{ ID string }{c.Request.WorkUnit})
			old, err := s.AdmitReviewer(t.Context(), c)
			if err != nil {
				t.Fatal(err)
			}
			terminal := parkRoleRouteFixture(t, s, old, scenario)
			c.Crew = replacementRouteCrew(t, c.Crew, scenario)
			c.Request.ContinuationRun, c.Request.RunID = c.Request.RunID, "review-resumed-"+scenario
			c.Request.ContextSourceRun, c.Request.AccountingSourceRun = c.Request.ContinuationRun, c.Request.ContinuationRun
			if scenario == "packet-change" {
				c.Acceptance += " changed"
			}
			next, err := s.AdmitReviewer(t.Context(), c)
			if scenario == "unknown-effect" || scenario == "unknown-usage" || scenario == "packet-change" {
				if !errors.Is(err, ErrConflict) {
					t.Fatal("unsafe Reviewer continuation admitted", err)
				}
				return
			}
			if err != nil {
				t.Fatal("route-only Reviewer continuation denied", err)
			}
			assertRoleRouteAdmission(t, s, old, next, terminal)
			if !reflect.DeepEqual(next.Admission.Review, old.Admission.Review) {
				t.Fatal("Reviewer packet changed")
			}
		})
	}
}

func TestFixRouteContinuation(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		for _, scenario := range []string{"route-only", "authority-change", "other-stop", "unknown-effect", "unknown-usage"} {
			t.Run(mode+"/"+scenario, func(t *testing.T) {
				s, c, _ := conflictFixFixture(t, mode)
				old, err := s.AdmitFix(t.Context(), c)
				if err != nil {
					t.Fatal(err)
				}
				terminal := parkRoleRouteFixture(t, s, old, scenario)
				c.Crew = replacementRouteCrew(t, c.Crew, scenario)
				c.Request.ContinuationRun, c.Request.RunID = c.Request.RunID, "fix-route-resumed"
				c.Request.Checkpoint, _ = json.Marshal(terminal.Progress)
				next, err := s.AdmitFix(t.Context(), c)
				if scenario == "unknown-effect" || scenario == "unknown-usage" || scenario == "packet-change" {
					if !errors.Is(err, ErrConflict) {
						t.Fatal("unsafe Fix continuation admitted", err)
					}
					return
				}
				if err != nil {
					t.Fatal("route-only Fix continuation denied", err)
				}
				assertRoleRouteAdmission(t, s, old, next, terminal)
				if next.Admission.Fix.AssignmentDigest != old.Admission.Fix.AssignmentDigest || next.Admission.Fix.PreviousRun != old.ID {
					t.Fatal("Fix assignment or park lineage changed")
				}
			})
		}
	}
}

func TestFixRouteReplacementAfterReopen(t *testing.T) {
	for _, mode := range []string{"original_implementer_resume", "isolated_fixer"} {
		t.Run(mode, func(t *testing.T) {
			s, c, _ := conflictFixFixture(t, mode)
			parked := finishReplacementAttempt(t, s, c, "account_unavailable")
			c.Crew = replacementRouteCrew(t, c.Crew, "route-only")
			c.Request.ContinuationRun, c.Request.RunID = c.Request.RunID, "corrected-route"
			prior := finishReplacementAttempt(t, s, c, "completed")
			c.Request.ReplacedRuns = []string{c.Request.RunID, "not-admitted"}
			c.Request.RunID = "corrected-route-replacement"
			reopened, err := OpenStore(t.Context(), s.db)
			if err != nil {
				t.Fatal(err)
			}
			next, err := reopened.AdmitFix(t.Context(), c)
			if err != nil {
				t.Fatal("corrected route lost replacement lineage", err)
			}
			if next.Admission.Budget.PreviousRun != prior.ID || next.Admission.Lane != prior.Admission.Lane || next.Admission.CrewDigest != prior.Admission.CrewDigest || next.Admission.Fix.PreviousRun != parked.ID {
				t.Fatal("replacement confused artifact, park and accounting predecessors")
			}
			r, _, err := reopened.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
			if err != nil || r.Budget.InputTokens != 137 {
				t.Fatal("corrected route replacement reset consumption", err)
			}
			replay, err := reopened.AdmitFix(t.Context(), c)
			if err != nil || !reflect.DeepEqual(next, replay) {
				t.Fatal("corrected route replacement replay changed", err)
			}
		})
	}
}

func parkRoleRouteFixture(t *testing.T, s *Store, m RunManifest, scenario string) LoopResult {
	t.Helper()
	r, _, err := s.beginLoop(t.Context(), LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
	if err != nil {
		t.Fatal(err)
	}
	r.Run, r.ManifestDigest, r.Outcome = m.ID, m.Digest, "account_unavailable"
	r.Progress = ProgressCheckpoint{Step: 1, Report: "retained own work"}
	r.Budget.Checkpoint, r.Budget.CheckpointRun = r.Progress, m.ID
	if scenario == "other-stop" {
		r.Outcome = "budget_exhausted"
	}
	if err := s.saveLoop(t.Context(), &r); err != nil {
		t.Fatal(err)
	}
	// Fault injection: continuation must reject retained unresolved evidence,
	// even if a caller attempts admission despite the owner's stop fence.
	if scenario == "unknown-effect" || scenario == "unknown-usage" {
		if scenario == "unknown-effect" {
			r.Budget.UnsettledEffects = []string{"pending-process"}
		} else {
			r.Budget.UnsettledEffects = []string{"pending-model"}
		}
		raw, _ := json.Marshal(r)
		if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func replacementRouteCrew(t *testing.T, c CrewMaterial, scenario string) CrewMaterial {
	t.Helper()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.content), &material); err != nil {
		t.Fatal(err)
	}
	material["ConfigRevision"] = material["ConfigRevision"].(float64) + 1
	material["Route"].(map[string]any)["Model"] = "replacement-model"
	if scenario == "authority-change" {
		material["Agent"].(map[string]any)["ID"] = "different-agent"
	}
	raw, _ := json.Marshal(material)
	next, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func assertRoleRouteAdmission(t *testing.T, s *Store, old, next RunManifest, terminal LoopResult) {
	t.Helper()
	if (next.Admission.Lane.Agent == old.Admission.Lane.Agent && next.Admission.Lane != old.Admission.Lane) || next.Admission.Execution.Workspace != old.Admission.Execution.Workspace || next.Admission.Budget.PreviousRun != old.ID || next.Admission.CrewDigest == old.Admission.CrewDigest {
		t.Fatal("route correction lost original work identity")
	}
	retained, err := s.Manifest(t.Context(), old.Admission.Lane, old.ID)
	if err != nil || !reflect.DeepEqual(retained, old) {
		t.Fatal("current Crew changed original admission", err)
	}
	resumed, _, err := s.beginLoop(t.Context(), LoopCommand{Run: next.ID, Lane: next.Admission.Lane})
	if err != nil || resumed.Budget.Identity != terminal.Budget.Identity || resumed.Budget.InputTokens != terminal.Budget.InputTokens {
		t.Fatal("route correction lost cumulative account", err)
	}
}
