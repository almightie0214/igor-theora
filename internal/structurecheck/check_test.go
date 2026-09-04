package structurecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckDefersManualExceptionsWhenDiscoveryIsIncomplete(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, root, "a.go", "package sample\n")
	target := writeTestFile(t, outside, "outside.go", "package outside\n")
	if err := os.Symlink(target, filepath.Join(root, "m.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}
	writeTestFile(t, root, "z.go", "package sample\n")
	writeManifestFixture(t, root, ExceptionManifest{
		SchemaVersion: 1, PolicyRevision: PolicyRevision,
		Entries: []ExceptionEntry{{
			Path: "z.go", Kind: ExceptionFixture, Metrics: []MetricKey{MetricFileLogicalLines},
			Reason: "large fixture", ReviewWhen: "fixture is regenerated",
		}},
	})

	result := Check(root)
	if len(result.OperationalFailures) != 1 || result.OperationalFailures[0].Kind != OperationalDiscovery {
		t.Fatalf("operational failures = %#v, want discovery failure", result.OperationalFailures)
	}
	if len(result.Files) != 1 || result.Files[0].Path != "a.go" {
		t.Fatalf("files = %#v, want metrics collected before failure", result.Files)
	}
	if len(result.Failures) != 0 || len(result.Exceptions) != 0 {
		t.Fatalf("incomplete discovery produced exception decisions: failures=%#v exceptions=%#v", result.Failures, result.Exceptions)
	}
}

func writeManifestFixture(t *testing.T, root string, manifest ExceptionManifest) {
	t.Helper()
	contents, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ExceptionManifestName), contents, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}
