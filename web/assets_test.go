package web

import "testing"

// The authenticated workspace imports this module during startup. Omitting it
// from the explicit embed list makes the production UI fail before connecting.
func TestProjectChangesAssetEmbedded(t *testing.T) {
	if _, err := Assets.ReadFile("project-changes.js"); err != nil {
		t.Fatalf("project metadata stream module must be served: %v", err)
	}
}
