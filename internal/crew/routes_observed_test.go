package crew

import (
	"testing"
)

func TestObservedRouteOptionsArePinnedAndDetached(t *testing.T) {
	r := routeFixture()
	r.Protocol = "codex-oauth"
	r.Effort = "high"
	r.Tier = "priority"
	r.LocalReserveTokens = 16000
	r.CatalogRevisions = map[AccountID]string{"account-a": "catalog-a", "account-b": "catalog-b"}
	if err := validateRoute(r); err != nil {
		t.Fatal(err)
	}
	canonical := canonicalRoutes([]RoleRoutePreference{r})
	r.CatalogRevisions["account-a"] = "changed"
	if canonical[0].CatalogRevisions["account-a"] != "catalog-a" {
		t.Fatal("mutable catalog authority")
	}
	for _, field := range []string{"effort", "reserve", "protocol", "catalog"} {
		candidate := canonical[0]
		switch field {
		case "effort":
			candidate.Effort = ""
		case "reserve":
			candidate.LocalReserveTokens = 0
		case "protocol":
			candidate.Protocol = ""
		case "catalog":
			candidate.CatalogRevisions = nil
		}
		if validateRoute(candidate) == nil {
			t.Fatal("missing explicit observed route field", field)
		}
	}
}
