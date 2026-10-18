package main

import (
	"strings"
	"testing"
)

// Keep the explicit prohibition on native DnD and the server-error sink guard.
// Role selection, pointer ordering and accessible names run in the account fixture.
func TestConsoleRoleDragReorder(t *testing.T) {
	views, js := mustConsoleAsset(t, "views.js"), mustConsoleAsset(t, "console.js")
	for _, banned := range []string{"draggable=", "dragstart", "dragover", "ondrop", "aria-grabbed"} {
		if strings.Contains(views+js, banned) {
			t.Fatal("non-pointer drag:", banned)
		}
	}
	if !strings.Contains(js, "node.innerHTML=V.esc(message)") {
		t.Fatal("server errors must be escaped at the HTML sink")
	}
}
