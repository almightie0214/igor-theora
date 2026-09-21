package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenFormatCorrectionReopen(t *testing.T) {
	for _, fault := range []string{"request", "result", "response"} {
		t.Run(fault, func(t *testing.T) { testTokenFormatCorrection(t, fault) })
	}
}

func TestTokenRequestIdentityCorrection(t *testing.T) {
	s, c, reserve, request := tokenConductorFixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		assessment := checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)
		if calls == 1 {
			assessment.Request = "previous-assessment"
		} else {
			var body struct {
				Input []struct{ Content []struct{ Text string } }
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Error(err)
			}
			found := false
			for _, item := range body.Input {
				for _, content := range item.Content {
					found = found || strings.Contains(content.Text, fmt.Sprintf("Request must equal %q", request.ID))
				}
			}
			if !found {
				t.Error("correction must identify the expected frozen request")
			}
		}
		fmt.Fprint(w, tokenAssessmentStream(assessment))
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	assessment, err := NewAgentExecutor(s, reserve).executeTokenConductor(t.Context(), c, httpExecutor, request)
	if err != nil || calls != 2 || assessment.Request != request.ID {
		t.Fatal("wrong assessment was accepted or correction failed", calls, assessment.Request, err)
	}
}

func testTokenFormatCorrection(t *testing.T, fault string) {
	s, c, reserve, request := tokenConductorFixture(t)
	ctx := context.Background()
	table, condition := "studio_token_requests", `NEW.invocation LIKE 'supervisor-format-%'`
	if fault == "result" {
		table, condition = "studio_token_results", "1=1"
	} else if fault == "response" {
		table, condition = "studio_http_responses", `NEW.dispatch LIKE 'supervisor-format-%'`
	}
	if _, err := s.db.Exec(`CREATE TRIGGER format_fault BEFORE INSERT ON ` + table + ` WHEN ` + condition + ` BEGIN SELECT RAISE(ABORT,'format response/request persistence fault'); END`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			stream := tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1))
			// Valid transport/terminal, invalid application field shape.
			stream = strings.ReplaceAll(stream, `\"Evidence\":[\"task\"]`, `\"Evidence\":[{\"Source\":\"task\"}]`)
			fmt.Fprint(w, stream)
			return
		}
		fmt.Fprint(w, tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)))
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	_, err := NewAgentExecutor(s, reserve).executeTokenConductor(ctx, c, httpExecutor, request)
	if err == nil {
		t.Fatal("injected persistence failure was not observed")
	}
	if _, err := s.db.Exec(`DROP TRIGGER format_fault`); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	httpExecutor.store = reopened
	a, err := NewAgentExecutor(reopened, reserve).executeTokenConductor(ctx, c, httpExecutor, request)
	if fault == "response" {
		assertUnknownTokenCorrection(t, reopened, calls, err)
		return
	}
	if err != nil || a.Request != request.ID || calls != 2 {
		t.Fatal("format attempt replay changed invocation count", calls, a.Request, err)
	}
	assertTokenCorrectionDurability(t, reopened, c, reserve, httpExecutor, request, a, &calls)
}

func assertUnknownTokenCorrection(t *testing.T, s *Store, calls int, cause error) {
	t.Helper()
	if !errors.Is(cause, ErrRunWaiting) || calls != 2 {
		t.Fatal("unknown correction HTTP intent was resent", calls, cause)
	}
	var corrections, results int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_corrections`).Scan(&corrections); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_results`).Scan(&results); err != nil || corrections != 1 || results != 0 {
		t.Fatal("unknown correction produced an assessment or another attempt", corrections, results, err)
	}
}

func assertTokenCorrectionDurability(t *testing.T, s *Store, c LoopCommand, reserve ReservationPort, httpExecutor *CodexExecutor, request budgetplan.Request, a budgetplan.Assessment, calls *int) {
	t.Helper()
	ctx := context.Background()
	var corrections, results int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_corrections`).Scan(&corrections); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_results`).Scan(&results); err != nil || corrections != 1 || results != 1 {
		t.Fatal(corrections, results, err)
	}
	if _, err := budgetplan.Decide(request, a); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAgentExecutor(s, reserve).executeTokenConductor(ctx, c, httpExecutor, request); err != nil || *calls != 2 {
		t.Fatal("cached assessment dispatched again", err)
	}
	if _, err := s.prepareTokenCorrection(ctx, c, request.ID, "unknown-invocation"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unknown invocation authorized correction", err)
	}
}
