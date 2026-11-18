package structurecheck

import "testing"

func TestCheckReportsDiscoveryFailureWithoutLosingMetrics(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "a.go", "package sample\n")
	writeTestFile(t, root, "z.go", "package sample\n")

	result := Check(root, []string{"a.go", "missing.go", "z.go"})
	if len(result.OperationalFailures) != 1 || result.OperationalFailures[0].Kind != OperationalDiscovery {
		t.Fatalf("operational failures = %#v, want discovery failure", result.OperationalFailures)
	}
	if len(result.Files) != 1 || result.Files[0].Path != "a.go" {
		t.Fatalf("files = %#v, want metrics collected before failure", result.Files)
	}
	if len(result.Failures) != 0 {
		t.Fatalf("incomplete discovery produced source failures: %#v", result.Failures)
	}
}
