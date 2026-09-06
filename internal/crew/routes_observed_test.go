package crew

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestObservedRouteOptionsArePinnedAndDetached(t *testing.T) {
	r := routeFixture()
	r.Protocol = "codex-oauth-profile-v2"
	r.Effort = "high"
	r.Tier = "priority"
	r.ContextPolicy = "codex-serialized-estimate-v1"
	r.CatalogRevisions = map[AccountID]string{"account-a": "catalog-a", "account-b": "catalog-b"}
	if err := validateRoute(r); err != nil {
		t.Fatal(err)
	}
	canonical := canonicalRoutes([]RoleRoutePreference{r})
	r.CatalogRevisions["account-a"] = "changed"
	if canonical[0].CatalogRevisions["account-a"] != "catalog-a" {
		t.Fatal("mutable catalog authority")
	}
	for _, field := range []string{"effort", "policy", "catalog"} {
		candidate := canonical[0]
		switch field {
		case "effort":
			candidate.Effort = ""
		case "policy":
			candidate.ContextPolicy = ""
		case "catalog":
			candidate.CatalogRevisions = nil
		}
		if validateRoute(candidate) == nil {
			t.Fatal("missing explicit observed route field", field)
		}
	}
	legacy, _ := json.Marshal(routeFixture())
	if strings.Contains(string(legacy), "Protocol") || strings.Contains(string(legacy), "CatalogRevisions") {
		t.Fatal("legacy canonical route changed")
	}
}
