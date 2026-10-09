package engine

import "testing"

func TestServiceTierReachesRequest(t *testing.T) {
	t.Parallel()
	for _, tiers := range []struct{ implementer, reviewer string }{
		{"priority", "default"},
		{" arbitrary value ", ""},
		{"", "priority"},
	} {
		t.Run(tiers.implementer+"/"+tiers.reviewer, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.deps.Roles.Implementer.ServiceTier = tiers.implementer
			f.deps.Roles.Reviewer.ServiceTier = tiers.reviewer
			f.e = New(f.deps)
			f.done()
			f.provider.mu.Lock()
			defer f.provider.mu.Unlock()
			seen := map[string]bool{}
			for _, req := range f.provider.requests {
				want := tiers.implementer
				if req.Model == "reviewer" {
					want = tiers.reviewer
				}
				if req.ServiceTier != want {
					t.Errorf("%s Request.ServiceTier = %q; want %q", req.Model, req.ServiceTier, want)
				}
				seen[req.Model] = true
			}
			if !seen["implementer"] || !seen["reviewer"] {
				t.Fatalf("missing role requests: %v", seen)
			}
		})
	}
}
