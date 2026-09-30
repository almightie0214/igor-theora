package studio

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func preservedManifestFixture(t *testing.T) (*sql.DB, string, string, map[string]any, map[string]any) {
	t.Helper()
	c := nativePreservedStudioFixture(t)
	snapshot, cleanup, err := flow.PreservedSourceNativeSnapshot(t.Context(), c.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	source, err := openPreservedNativeSource(t.Context(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	var project, execution string
	var admission, claim []byte
	err = source.QueryRowContext(t.Context(), `SELECT s.project,s.node_run,s.admission,e.evidence
 FROM studio_runs s JOIN flow_events e ON e.project=s.project AND e.run_id=s.node_run
 WHERE json_extract(s.admission,'$.Review') IS NULL AND json_extract(e.evidence,'$.Request.RunID')=s.node_run
 ORDER BY e.sequence LIMIT 1`).Scan(&project, &execution, &admission, &claim)
	if err != nil {
		t.Fatal(err)
	}
	var manifest, receipt map[string]any
	if json.Unmarshal(admission, &manifest) != nil || json.Unmarshal(claim, &receipt) != nil {
		t.Fatal("invalid native fixture")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "manifests.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err = db.Exec(`CREATE TABLE studio_runs(run_id TEXT PRIMARY KEY,project TEXT,node_run TEXT,admission BLOB);
 CREATE TABLE flow_events(sequence INTEGER PRIMARY KEY,project TEXT,run_id TEXT,evidence BLOB);`); err != nil {
		t.Fatal(err)
	}
	return db, project, execution, manifest, receipt
}

func insertPreservedManifest(t *testing.T, db *sql.DB, run, project, execution string, manifest map[string]any, sequence int, receipt map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO studio_runs VALUES(?,?,?,?)`, run, project, execution, raw); err != nil {
		t.Fatal(err)
	}
	if receipt != nil {
		claim, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO flow_events VALUES(?,?,?,?)`, sequence, project, execution, claim); err != nil {
			t.Fatal(err)
		}
	}
	return raw
}

func TestPreservedSourceManifestRetainsReadonlyReviewWithoutMutableAllocation(t *testing.T) {
	db, project, execution, manifest, receipt := preservedManifestFixture(t)
	insertPreservedManifest(t, db, "run-implementation", project, execution, manifest, 1, receipt)
	workspace := manifest["Execution"].(map[string]any)["Workspace"].(string)
	allocationRaw, err := os.ReadFile(filepath.Join(filepath.Dir(workspace), "receipt.json"))
	var allocation originalNativeAllocation
	if err != nil || json.Unmarshal(allocationRaw, &allocation) != nil || allocation.GitRepository == "" {
		t.Fatal("original allocation unavailable", err)
	}
	manifest["Execution"].(map[string]any)["Workspace"] = allocation.GitRepository
	manifest["Origin"].(map[string]any)["NodeRun"].(map[string]any)["RunID"] = "readonly-review"
	manifest["Review"] = map[string]any{"Candidate": map[string]any{"Commit": "retained-candidate"}}
	raw := insertPreservedManifest(t, db, "run-review", project, "readonly-review", manifest, 0, nil)
	out := PreservedSourceSeal{WorkspacePreserved: true}
	if err := readPreservedManifests(t.Context(), db, &out); err != nil {
		t.Fatal(err)
	}
	if !out.WorkspacePreserved || len(out.Workspaces) != 1 || out.Workspaces[0].Path != workspace {
		t.Fatal("read-only review blocked mutable preservation", out.Limitations)
	}
	for _, evidence := range out.Evidence {
		if evidence.Kind == "original_manifest" && evidence.Identity == "run-review" && string(evidence.Raw) == string(raw) {
			return
		}
	}
	t.Fatal("read-only review candidate manifest not retained")
}

func TestPreservedSourceManifestLatestWriterUsesOriginalClaimSequence(t *testing.T) {
	db, project, execution, manifest, receipt := preservedManifestFixture(t)
	insertPreservedManifest(t, db, "run-a-latest", project, execution, manifest, 2, receipt)
	manifest["Origin"].(map[string]any)["NodeRun"].(map[string]any)["RunID"] = "older-execution"
	receipt["Request"].(map[string]any)["RunID"] = "older-execution"
	insertPreservedManifest(t, db, "run-z-older", project, "older-execution", manifest, 1, receipt)
	out := PreservedSourceSeal{WorkspacePreserved: true}
	if err := readPreservedManifests(t.Context(), db, &out); err != nil {
		t.Fatal(err)
	}
	if !out.WorkspacePreserved || len(out.Workspaces) != 1 || out.Workspaces[0].Execution != execution {
		t.Fatal("random run identity selected an older writer", out.Limitations)
	}
	count := 0
	for _, evidence := range out.Evidence {
		if evidence.Kind == "original_manifest" {
			count++
		}
	}
	if count != 2 {
		t.Fatal("older immutable manifest lost", count)
	}
}

func TestPreservedSourceMutableManifestRequiresOriginalClaimEvidence(t *testing.T) {
	for _, kind := range []string{"missing", "wrong-project"} {
		t.Run(kind, func(t *testing.T) {
			db, project, execution, manifest, receipt := preservedManifestFixture(t)
			if kind == "missing" {
				receipt = nil
			} else {
				receipt["Request"].(map[string]any)["Project"] = "different-project"
			}
			insertPreservedManifest(t, db, "run-unproved", project, execution, manifest, 1, receipt)
			out := PreservedSourceSeal{WorkspacePreserved: true}
			if err := readPreservedManifests(t.Context(), db, &out); !errors.Is(err, ErrConflict) {
				t.Fatal("unproved chronology accepted", err)
			}
		})
	}
}
