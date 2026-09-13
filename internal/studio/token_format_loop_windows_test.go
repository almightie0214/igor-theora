package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTokenFormatCorrectionResumesSameAgentLoop(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE TRIGGER stop_before_format BEFORE INSERT ON studio_token_corrections BEGIN SELECT RAISE(ABORT,'retain malformed response before correction'); END`); err != nil {
		t.Fatal(err)
	}
	ledger := tokenCheckpointLedger{}
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}, AllocationPort: &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}}
	supervisors, workers := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		request, supervisor := readTokenRequest(r)
		if supervisor {
			supervisors++
			stream := tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 1000}, 1))
			if supervisors == 1 {
				stream = strings.ReplaceAll(stream, `\"Evidence\":[\"task\"]`, `\"Evidence\":[{\"Source\":\"format-private-marker\"}]`)
			} else if !strings.Contains(string(raw), "exact field types") {
				t.Error("format feedback missing from the correction request")
			}
			fmt.Fprint(w, stream)
			return
		}
		workers++
		if strings.Contains(string(raw), "format-private-marker") || strings.Contains(string(raw), "failed the response contract") {
			t.Error("supervisor protocol conversation leaked to the worker")
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	if _, err := NewAgentExecutor(s, reserve).ExecuteCodex(ctx, command, httpExecutor); !errors.Is(err, ErrRunWaiting) || supervisors != 1 || workers != 0 {
		t.Fatal("original invalid response did not remain waiting", supervisors, workers, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER stop_before_format`); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	httpExecutor.store = reopened
	result, err := NewAgentExecutor(reopened, reserve).ExecuteCodex(ctx, command, httpExecutor)
	assertFormatLoopCompletion(t, c.Run, result, err, supervisors, workers, len(ledger.grants))
}

func assertFormatLoopCompletion(t *testing.T, run AgentRunID, result LoopResult, err error, supervisors, workers, grants int) {
	t.Helper()
	if err != nil || result.Outcome != "completed" || result.Run != run || supervisors != 2 || workers != 1 || grants != 1 {
		t.Fatal("same loop recovery failed", result.Outcome, supervisors, workers, grants, err)
	}
	used, samples, err := tokenUsage(*result.Budget)
	if err != nil || used == nil || len(samples) != 1 || len(result.Budget.InvocationMeters) != 3 {
		t.Fatal("supervisor correction changed worker accounting", used, len(samples), err)
	}
}
