package structurecheck

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckReportsDiscoveryFailureWithoutLosingMetrics(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, root, "a.go", "package sample\n")
	target := writeTestFile(t, outside, "outside.go", "package outside\n")
	if err := os.Symlink(target, filepath.Join(root, "m.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}
	writeTestFile(t, root, "z.go", "package sample\n")

	result := Check(root)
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
