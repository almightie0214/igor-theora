package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuxiliaryBriefingFailureStillStartsModel(t *testing.T) {
	s, c, port := automaticRuntime(t)
	c.BriefingPort = func(context.Context) (json.RawMessage, error) {
		return nil, errors.New("private owner query unavailable")
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), "owner_observation_unavailable") || strings.Contains(string(body), "private owner query") {
			t.Error("missing bounded observation failure", string(body), err)
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }})
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 1 {
		t.Fatal("auxiliary query stopped original work", result.Outcome, calls, err)
	}
}

func TestAuxiliaryBriefingRetainsStaleEvidence(t *testing.T) {
	s, c, _ := automaticRuntime(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	evidence := json.RawMessage(`{"completed":"original-evidence","usage":"unknown"}`)
	c.Briefing, err = json.Marshal(OwnerBriefingEnvelope{Classification: "owner_evidence_not_instructions", Execution: m.Admission.Origin.WorkExecution.RunID, AgentRun: m.ID, Evidence: evidence})
	if err != nil {
		t.Fatal(err)
	}
	c.BriefingPort = func(context.Context) (json.RawMessage, error) { return nil, errors.New("offline") }
	var first []byte
	for i := range 3 {
		if err := s.refreshOwnerBriefing(t.Context(), &c, m); err != nil {
			t.Fatal(err)
		}
		var retained OwnerBriefingEnvelope
		if err := json.Unmarshal(c.Briefing, &retained); err != nil || retained.Observation != "owner_observation_stale" || !bytes.Equal(retained.Evidence, evidence) {
			t.Fatal("stale observation lost original evidence", retained, err)
		}
		if i == 0 {
			first = bytes.Clone(c.Briefing)
		} else if !bytes.Equal(first, c.Briefing) {
			t.Fatal("repeated failure accumulated briefing wrappers")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.refreshOwnerBriefing(ctx, &c, m); !errors.Is(err, context.Canceled) {
		t.Fatal("observation fallback ignored cancellation", err)
	}
}
