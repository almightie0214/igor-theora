package structurecheck

import (
	"os"
	"strings"
	"testing"
)

func TestPolicyMaterialCoversProductionRules(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "policy.go" || name == "report.go" {
			continue
		}
		if _, err := policySources.ReadFile(name); err != nil {
			t.Errorf("production rule file %s is missing from policy material: %v", name, err)
		}
	}
}
