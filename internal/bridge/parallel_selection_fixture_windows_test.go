//go:build theora_fixture && windows

package bridge

import (
	"context"
	"net/http"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestParallelSelectionReceiptUsesOneFlowReservation(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: wire})
	account, catalog := fixtureOperatorAccount(t, rt, "selection")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{account}, []studio.CodexObservations{catalog})
	binding.Crew.Profile = crew.ProfileID(crew.RoleImplementer)
	publishProductionNodes(t, rt)
	claim, err := rt.root.flow.Claim(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "claim-selection"})
	if err != nil || claim.Request == nil {
		t.Fatalf("claim: %+v %v", claim, err)
	}
	manifest, err := rt.agents.admit(ctx, *claim.Request, binding)
	if err != nil {
		t.Fatal(err)
	}
	command := studio.SelectionCommand{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "same-invocation", Dispatch: "same-dispatch"}
	var selections [2]studio.SelectionReceipt
	var reservations [2]studio.ReservationResult
	for _, err := range parallelCallActions(func(i int) error {
		var err error
		selections[i], reservations[i], err = rt.agents.store.SelectCall(ctx, command, selectionReservationPort(rt.root.flow))
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if selections[0].ID == "" || selections[0].ID != selections[1].ID || selections[0].Cursor != 1 || selections[1].Cursor != 1 || reservations[0] != reservations[1] || reservations[0].ReservationID == "" {
		t.Fatalf("duplicate selection identity: %+v %+v", selections, reservations)
	}
	assertSingleSelectionHold(t, rt, reservations[0].Binding.Route)
}

func assertSingleSelectionHold(t *testing.T, rt *bridgeRuntime, route studio.SelectionRoute) {
	t.Helper()
	for _, query := range []string{
		`SELECT count(*) FROM studio_selections`,
		`SELECT count(*) FROM studio_selection_reservations`,
		`SELECT count(DISTINCT reservation_id) FROM flow_call_holds`,
	} {
		var count int
		if err := rt.database.QueryRow(query).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: %d %v", query, count, err)
		}
	}
	capacity, err := selectionReservationPort(rt.root.flow).Availability(context.Background(), route)
	if err != nil || capacity.Used != 1 {
		t.Fatalf("duplicate capacity: %+v %v", capacity, err)
	}
}
