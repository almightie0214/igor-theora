package flow

import (
	"context"
	"testing"
)

func TestResourceObservationsSharedQuarantine(t *testing.T) {
	r, reservation := callSettlementFixture(t)
	ctx := context.Background()
	if _, err := r.SettleCall(ctx, SettleCallCommand{CommandID: "unknown", Reservation: reservation, Outcome: CallEffectUnknown, EvidenceRef: "trusted/unknown"}); err != nil {
		t.Fatal(err)
	}
	for _, project := range []ProjectKey{reservation.Binding.Project, "other-project"} {
		got, err := r.QueryCallResources(ctx, project)
		if err != nil || len(got) != 4 {
			t.Fatalf("resources: %+v %v", got, err)
		}
		for _, row := range got {
			expected := 0
			if project == reservation.Binding.Project {
				expected = 1
			}
			if row.Held != 1 || row.Quarantined != 1 || row.ProjectHeld != expected || row.Capacity != 2 {
				t.Fatalf("shared hold: %+v", row)
			}
		}
	}
	assertCallHolds(t, r, 4)
}
