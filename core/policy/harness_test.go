package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHarnessContractIsGeneric(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, word := range []string{"DESIGN.md", "legacy-core", "core/p1", ".theora/drafts"} {
		if strings.Contains(text, word) {
			t.Errorf("harness contains Theora-only detail %q", word)
		}
	}
	if strings.Count(text, "OPERATOR-BRIEF.md") != 1 {
		t.Error("harness must point once to the Theora operator brief")
	}
}
