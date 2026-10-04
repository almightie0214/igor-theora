package studio

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

func TestStoppedWorkConcurrentSealOnce(t *testing.T) {
	s, c, wire, b := stoppedWorkFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	// Both callers read the same unsealed evidence before either may write.
	first, command, _, err := s.stoppedWorkSource(t.Context(), m, b)
	if err != nil {
		t.Fatal(err)
	}
	second, _, _, err := s.stoppedWorkSource(t.Context(), m, b)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("proof mismatch", err)
	}
	result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	results := make(chan error, 2)
	for _, proof := range []StoppedWorkEvidence{first, second} {
		go func() { <-release; results <- s.sealStoppedWork(t.Context(), m, proof, result, calls, b) }()
	}
	close(release)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal("concurrent seal", err)
		}
	}
	assertStoppedSealHistory(t, s, c, m, wire)
	assertStoppedRaceConsumption(t, s, c.Run, 1)
}
func TestStoppedWorkLateWaitRacesSeal(t *testing.T) {
	for _, sealFirst := range []bool{false, true} {
		name := "wait-first"
		if sealFirst {
			name = "seal-first"
		}
		t.Run(name, func(t *testing.T) {
			s, c, wire, b := stoppedWorkFixture(t)
			// Isolated fixture restores the instant just before the original executor's
			// late Stop observation. The observation itself uses the real owner writer.
			if _, err := s.db.Exec(`UPDATE studio_loops SET state='executing' WHERE run_id=? AND result IS NULL`, c.Run); err != nil {
				t.Fatal(err)
			}
			m, err := s.Manifest(t.Context(), c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			proof, command, terminal, err := s.stoppedWorkSource(t.Context(), m, b)
			if err != nil || terminal {
				t.Fatal("unsealed source", terminal, err)
			}
			result, calls, err := s.stoppedWorkJournal(t.Context(), m, command)
			if err != nil {
				t.Fatal(err)
			}
			c.Claim, c.cursor = &proof.Owner, new(int64)
			*c.cursor = proof.Cursor
			result.owner, result.cursor = c.Claim, c.cursor
			ctx, cancel := context.WithCancel(NewAgentExecutor(s, ExecutionAuthority{}).loopContext(t.Context(), c))
			cancel()
			if sealFirst {
				stoppedRaceSealFirst(t, s, c, m, b, proof, result, calls, ctx)
			} else {
				stoppedRaceWaitFirst(t, s, c, m, b, proof, result, calls, ctx)
			}
			assertStoppedSealHistory(t, s, c, m, wire)
			assertStoppedRaceConsumption(t, s, c.Run, 1)
		})
	}
}

func assertStoppedRaceConsumption(t *testing.T, s *Store, run AgentRunID, want int) {
	t.Helper()
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_consumptions WHERE run_id=?`, run).Scan(&count); err != nil || count != want {
		t.Fatal("consumption count", count, want, err)
	}
}

func stoppedRaceRows(t *testing.T, s *Store, run AgentRunID) [][]byte {
	t.Helper()
	var loop, budget, evidence, consumption []byte
	if err := s.db.QueryRow(`SELECT json_array(state,phase,cursor,hex(result),hex(owner),hex(checkpoint),hex(checkpoint_digest),hex(reason)) FROM studio_loops WHERE run_id=?`, run).Scan(&loop); err != nil {
		t.Fatal(err)
	}
	budget = stoppedLoopBudget(t, s, run)
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_consumptions WHERE run_id=?`, run).Scan(&consumption); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_run_evidence WHERE run_id=?`, run).Scan(&evidence); err != nil {
		t.Fatal(err)
	}
	return [][]byte{bytes.Clone(loop), bytes.Clone(budget), bytes.Clone(evidence), bytes.Clone(consumption)}
}

func stoppedRaceSealFirst(t *testing.T, s *Store, c LoopCommand, m RunManifest, b WorkRecoveryBinding, proof StoppedWorkEvidence, result LoopResult, calls []ToolCall, ctx context.Context) {
	t.Helper()
	if err := s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err != nil {
		t.Fatal(err)
	}
	before := stoppedRaceRows(t, s, c.Run)
	if err := s.suspendLoop(ctx, c, InvocationRequest{}, &result, context.Canceled); !errors.Is(err, ErrConflict) && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("late owner overwrote seal", err)
	}
	if !reflect.DeepEqual(before, stoppedRaceRows(t, s, c.Run)) {
		t.Fatal("losing late wait wrote durable rows")
	}
}

func stoppedRaceWaitFirst(t *testing.T, s *Store, c LoopCommand, m RunManifest, b WorkRecoveryBinding, proof StoppedWorkEvidence, result LoopResult, calls []ToolCall, ctx context.Context) {
	t.Helper()
	if err := s.suspendLoop(ctx, c, InvocationRequest{}, &result, context.Canceled); !errors.Is(err, ErrRunWaiting) {
		t.Fatal("late wait", err)
	}
	if *c.cursor != proof.Cursor+1 {
		t.Fatal("late wait did not advance cursor")
	}
	before := stoppedRaceRows(t, s, c.Run)
	if err := s.sealStoppedWork(t.Context(), m, proof, result, calls, b); !errors.Is(err, ErrConflict) {
		t.Fatal("stale seal accepted", err)
	}
	if !reflect.DeepEqual(before, stoppedRaceRows(t, s, c.Run)) {
		t.Fatal("losing seal wrote durable rows")
	}
	assertStoppedRaceConsumption(t, s, c.Run, 0)
	proof, command, terminal, err := s.stoppedWorkSource(t.Context(), m, b)
	if err != nil || terminal {
		t.Fatal("reobserve", terminal, err)
	}
	result, calls, err = s.stoppedWorkJournal(t.Context(), m, command)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.sealStoppedWork(t.Context(), m, proof, result, calls, b); err != nil {
		t.Fatal("fresh proof seal", err)
	}
}
