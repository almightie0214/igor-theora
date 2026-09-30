package studio

import (
	"context"
	"encoding/json"
	"testing"
)

func TestFixReplacementRejectsUnsafeAccountingPredecessors(t *testing.T) {
	for _, mutation := range []string{"unknown-effect", "unsettled-usage", "nonterminal", "other-node", "other-assignment", "missing-chain", "reordered-chain"} {
		t.Run(mutation, func(t *testing.T) {
			s, c, _, _ := fixFixture(t, "original_implementer_resume")
			ctx := context.Background()
			prior := finishReplacementAttempt(t, s, c, "completed")
			c.Request.ReplacedRuns = []string{c.Request.RunID}
			c.Request.RunID = "replacement"
			switch mutation {
			case "unknown-effect", "unsettled-usage", "nonterminal":
				var raw []byte
				if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, prior.ID).Scan(&raw); err != nil {
					t.Fatal(err)
				}
				var r LoopResult
				if err := json.Unmarshal(raw, &r); err != nil {
					t.Fatal(err)
				}
				if mutation == "unknown-effect" {
					r.Budget.UnsettledEffects = []string{"unknown"}
				}
				if mutation == "unsettled-usage" {
					r.Budget.UnsettledEffects = []string{"unsettled"}
				}
				raw, _ = json.Marshal(r)
				if mutation == "nonterminal" {
					raw = nil
				}
				if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, prior.ID); err != nil {
					t.Fatal(err)
				}
			case "other-node":
				c.Request.WorkUnit = "other"
			case "other-assignment":
				input := c.Request.Material.Inputs["assignment"]
				input.Digest[0] ^= 1
				c.Request.Material.Inputs["assignment"] = input
			case "missing-chain":
				c.Request.ReplacedRuns = nil
			case "reordered-chain":
				finishReplacementAttempt(t, s, c, "completed")
				c.Request.ReplacedRuns = []string{c.Request.RunID, prior.Admission.Origin.WorkExecution.RunID}
				c.Request.RunID = "third"
			}
			m, err := s.AdmitFix(ctx, c)
			if err == nil {
				_, _, err = s.beginLoop(ctx, LoopCommand{Run: m.ID, Lane: m.Admission.Lane})
			}
			if err == nil {
				t.Fatal("unsafe replacement executed")
			}
		})
	}
}
