package studio

import (
	"bytes"
	"context"
	"testing"
)

func TestStoppedLoopWaitKeepsOwnerAndAdmissionFences(t *testing.T) {
	for _, mode := range []string{"cancelled", "live-context", "stale-owner", "stale-cursor"} {
		t.Run(mode, func(t *testing.T) {
			s, c, _ := loopFixture(t)
			m, err := s.Manifest(t.Context(), c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			claim := originExecutionClaim(m.Admission.Origin.WorkExecution)
			c.Claim, c.cursor = &claim, new(int64)
			r, fresh, err := s.beginLoop(t.Context(), c)
			if err != nil || !fresh {
				t.Fatal(fresh, err)
			}
			r.Run, r.ManifestDigest, r.owner, r.cursor = c.Run, m.Digest, c.Claim, c.cursor
			guardCalls := 0
			e := NewAgentExecutor(s, ExecutionAuthority{Guard: func(context.Context, CallExecutionClaim, func() error) error { guardCalls++; return ErrConflict }})
			ctx, cancel := context.WithCancel(e.loopContext(t.Context(), c))
			defer cancel()
			if mode != "live-context" {
				cancel()
			}
			if mode == "stale-owner" {
				nextClaim := claim
				nextClaim.Epoch++
				nextClaim.ClaimToken += "-takeover"
				next := c
				next.Claim, next.cursor = &nextClaim, new(int64)
				if found, err := s.acquireLoop(t.Context(), next); err != nil || !found {
					t.Fatal("owner takeover", found, err)
				}
			}
			if mode == "stale-cursor" {
				*c.cursor++
			}
			budgetBefore := stoppedLoopBudget(t, s, c.Run)
			err = s.suspendLoop(ctx, c, InvocationRequest{}, &r, context.Canceled)
			assertStoppedLoopFence(t, s, c.Run, mode, guardCalls, budgetBefore, err)
		})
	}
}

func stoppedLoopBudget(t *testing.T, s *Store, run AgentRunID) []byte {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertStoppedLoopFence(t *testing.T, s *Store, run AgentRunID, mode string, guardCalls int, budgetBefore []byte, err error) {
	t.Helper()
	if mode != "cancelled" && !bytes.Equal(budgetBefore, stoppedLoopBudget(t, s, run)) {
		t.Fatal("rejected observation changed accounting")
	}
	var state string
	if queryErr := s.db.QueryRow(`SELECT state FROM studio_loops WHERE run_id=?`, run).Scan(&state); queryErr != nil {
		t.Fatal(queryErr)
	}
	if mode == "cancelled" {
		if err != ErrRunWaiting || state != "waiting" || guardCalls != 0 {
			t.Fatal("late wait not persisted", state, guardCalls, err)
		}
	} else if err == nil || state != "executing" {
		t.Fatal("fence bypassed", mode, state, err)
	}
	if mode == "live-context" && guardCalls == 0 {
		t.Fatal("ordinary admission guard skipped")
	}
}
