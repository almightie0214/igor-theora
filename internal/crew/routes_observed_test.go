package crew

import (
	"testing"
)

func TestObservedRouteOptionsArePinnedAndDetached(t *testing.T) {
	r := routeFixture()
	r.Protocol = "codex-oauth"
	r.Effort = "high"
	r.Tier = "priority"
	if err := validateRoute(r); err != nil {
		t.Fatal(err)
	}
	canonical := canonicalRoutes([]RoleRoutePreference{r})
	for _, field := range []string{"effort", "protocol"} {
		candidate := canonical[0]
		switch field {
		case "effort":
			candidate.Effort = ""
		case "protocol":
			candidate.Protocol = ""
		}
		if validateRoute(candidate) == nil {
			t.Fatal("missing explicit observed route field", field)
		}
	}
}
