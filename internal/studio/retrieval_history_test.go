package studio

import (
	"database/sql"
	"reflect"
	"testing"
)

func TestRetrievalHistoryKeepsOriginalInclusion(t *testing.T) {
	f := composedRetrievalContextFixture(t)
	request := cloneInvocationRequest(f.command.Request)
	if err := f.store.transaction(t.Context(), func(tx *sql.Tx) error {
		return recordIncludedRetrievalTx(t.Context(), tx, f.command.Run, request)
	}); err != nil {
		t.Fatal(err)
	}
	request.ID += "-next"
	expected := cloneInvocationRequest(request)
	if err := f.store.prepareRetrievalHistory(t.Context(), f.command.Run, &request); err != nil || !reflect.DeepEqual(request, expected) {
		t.Fatal("delivered retrieval was rewritten", err)
	}
	if err := f.store.transaction(t.Context(), func(tx *sql.Tx) error {
		return recordIncludedRetrievalTx(t.Context(), tx, f.command.Run, request)
	}); err != nil {
		t.Fatal("retained retrieval rejected on the next call", err)
	}
	assertObservationKinds(t, f.store, f.command.Run, map[string]int{"selected": 1, "included": 1})
	if err := f.store.prepareRetrievalHistory(t.Context(), "unrelated-run", &request); err == nil {
		t.Fatal("unrelated Session reused another Session's inclusion")
	}
}

func TestRetrievalUnsentInputGetsFirstDeliveryIdentity(t *testing.T) {
	f := composedRetrievalContextFixture(t)
	request := cloneInvocationRequest(f.command.Request)
	previous := request.Retrieval[0].Observation
	request.ID += "-replacement"
	if err := f.store.prepareRetrievalHistory(t.Context(), f.command.Run, &request); err != nil {
		t.Fatal(err)
	}
	if request.Retrieval[0].Observation == previous || validateInvocationRetrieval(request) != nil {
		t.Fatal("never-delivered input kept another invocation's inclusion identity")
	}
	assertObservationKinds(t, f.store, f.command.Run, map[string]int{"selected": 1})
}
