package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
)

func TestCodexPoolExcludesRefreshUnknown(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(map[bool]string{false: "A-first", true: "A-last"}[reverse], func(t *testing.T) {
			s, c, reserve := productionRouteFixture(t)
			ctx := context.Background()
			b, observed := observedAccount(t, s, "two")
			m, err := s.Manifest(ctx, c.Lane, c.Run)
			if err != nil {
				t.Fatal(err)
			}
			var material map[string]any
			json.Unmarshal(m.Admission.Crew, &material)
			route := admittedRoute{}
			raw, _ := json.Marshal(material["Route"])
			json.Unmarshal(raw, &route)
			route.FixedAccount = ""
			route.ApprovedPool = []AccountID{c.Prepared.ID, b.ID}
			if reverse {
				route.ApprovedPool = []AccountID{b.ID, c.Prepared.ID}
			}
			route.CatalogRevisions[b.ID] = observed.Catalog.Revision
			material["Route"] = route
			raw, _ = json.Marshal(material)
			captured, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
			if err != nil {
				t.Fatal(err)
			}
			origin := m.Admission.Origin
			origin.NodeRun.RunID += "-pool"
			next, err := s.Admit(ctx, AdmissionCommand{Lane: c.Lane, Origin: origin, Crew: captured, Execution: m.Admission.Execution, ContextView: "pool-view", Budget: m.Admission.Budget})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.claimRefresh(ctx, c.Prepared); err != nil {
				t.Fatal(err)
			}
			selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: next.ID, Invocation: "pool-inv", Dispatch: "pool-dispatch"}, reserve)
			if err != nil || selected.Binding.Route.Account != string(b.ID) {
				t.Fatal("healthy B blocked", err)
			}
			var count int
			s.db.QueryRow(`SELECT count(*) FROM studio_refresh_claims WHERE credential=? AND state='refresh_unknown'`, c.Prepared.CredentialRevision).Scan(&count)
			if count != 1 {
				t.Fatal("unknown claim changed")
			}
			var seq int
			var name, path string
			s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path)
			s.Shutdown()
			s.db.Close()
			_, s = openJournal(t, path)
			if _, err = s.BindPreparedGrant(ctx, c.Prepared); !errors.Is(err, ErrRefreshUnknown) {
				t.Fatal("reopen cleared unknown", err)
			}
			if _, _, err = s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "fixed-after-unknown", Dispatch: "fixed-unknown-dispatch"}, reserve); !errors.Is(err, ErrRefreshUnknown) {
				t.Fatal("fixed unknown account selected", err)
			}
			reserve.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
				return SelectionCapacity{false, 2, 2}, nil
			}
			if _, _, err = s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: next.ID, Invocation: "pool-full", Dispatch: "pool-full-dispatch"}, reserve); !errors.Is(err, ErrAccountUnavailable) {
				t.Fatal("shared full group bypassed", err)
			}
		})
	}
}
