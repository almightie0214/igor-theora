package flow

import "testing"

// MaestroConflictFixture exposes the existing conflict admission fixture only to
// external integration tests, without production fixture or storage authority.
func MaestroConflictFixture(t *testing.T) (Root, func(Root) Root) {
	t.Helper()
	r, _ := analysisFixture(t)
	return r, func(r Root) Root { return reopenDevelopmentDatabase(t, r) }
}
