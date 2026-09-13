package incident

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRepairAssessmentTransportRejectsIncompleteObservation(t *testing.T) {
	_, _, a, _ := repairFixture(t)
	valid, _ := json.Marshal(a)
	for _, field := range []string{"EffectsSettled", "BudgetAvailable", "WithinScope", "Head"} {
		t.Run(field, func(t *testing.T) {
			var object map[string]json.RawMessage
			json.Unmarshal(valid, &object)
			delete(object, field)
			raw, _ := json.Marshal(object)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(raw) }))
			defer server.Close()
			peer := &processFlowPeer{session: peerSession{Origin: server.URL, Project: "p", Bearer: "private-fixture-token"}, client: server.Client()}
			if _, err := peer.AssessConflictRepair(context.Background(), "p", "source"); err == nil {
				t.Fatal("missing observation became false or empty")
			}
		})
	}
	if err := validateAssessmentFields(valid); err != nil {
		t.Fatal("complete observation rejected", err)
	}
}
