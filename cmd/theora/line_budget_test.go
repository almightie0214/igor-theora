package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/policy"
)

func TestConsoleBudgetIgnoresOverride(t *testing.T) {
	root := t.TempDir()
	cap := `{"core_lines":100,"core_package_lines":100,"cmd_theora_lines":100,"core_packages":12,"sqlite_tables":5}`
	if err := os.WriteFile(filepath.Join(root, "theora.budget.json"), []byte(cap), 0600); err != nil {
		t.Fatal(err)
	}
	before := consoleBudget(root)
	if before["error"] != "" {
		t.Fatal(before)
	}
	t.Setenv("THEORA_BUDGET_FILE", filepath.Join(t.TempDir(), "missing"))
	if after := consoleBudget(root); !reflect.DeepEqual(before, after) {
		t.Fatal("console read gate limits", before, after)
	}
}

func TestTheoraMarkerSetsRules(t *testing.T) {
	t.Parallel()
	for _, marked := range []bool{false, true} {
		name := "absent"
		if marked {
			name = "present"
		}
		t.Run(name, func(t *testing.T) {
			dir := gitProject(t)
			marker := filepath.Join(dir, "docs", "core", "REVIEW-PROTOCOL.md")
			if marked {
				writeTestFile(t, marker, "Theora marker")
				gitTest(t, dir, "add", "docs/core/REVIEW-PROTOCOL.md")
				gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Mark main")
			}
			// Both the checkout head and its editable files disagree with main.
			gitTest(t, dir, "checkout", "-b", "editable")
			if marked {
				gitTest(t, dir, "rm", "docs/core/REVIEW-PROTOCOL.md")
			} else {
				writeTestFile(t, marker, "Checkout-only marker")
				gitTest(t, dir, "add", "docs/core/REVIEW-PROTOCOL.md")
			}
			gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Opposite checkout marker")
			repo, err := gitops.Open(context.Background(), dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			deps := engine.Deps{Git: engine.RepoGit{Repo: repo}}
			if err := attachLineBudget(context.Background(), &deps); err != nil {
				t.Fatal(err)
			}
			if deps.TheoraRules != marked || (deps.MeasureLines != nil) != marked || (deps.ReadLineBudget != nil) != marked {
				t.Fatalf("main marker=%v rules=%v measure=%v read=%v", marked, deps.TheoraRules, deps.MeasureLines != nil, deps.ReadLineBudget != nil)
			}
		})
	}
}

func TestLineBudgetAdapter(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Dir(filepath.Dir(root))
	measured, err := policy.MeasureBudget(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := measureLines(root)
	want := engine.LineBudget{CoreLines: measured.CoreLines, CorePackageLines: measured.CorePackageLines, CmdTheoraLines: measured.CmdTheoraLines, CorePackages: measured.CorePackages, SQLiteTables: measured.SQLiteTables, PackageLines: measured.PackageLines}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, measured, err)
	}
	t.Logf("measured five keys: %+v", measured.Budget)
	cap, err := policy.ReadBudget(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("checkout limits: %+v", cap)
	data, err := json.Marshal(cap)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("THEORA_BUDGET_FILE", filepath.Join(t.TempDir(), "missing"))
	parsed, err := readLineBudget(data)
	if err != nil || !reflect.DeepEqual(parsed, engine.LineBudget{CoreLines: cap.CoreLines, CorePackageLines: cap.CorePackageLines, CmdTheoraLines: cap.CmdTheoraLines, CorePackages: cap.CorePackages, SQLiteTables: cap.SQLiteTables}) {
		t.Fatal(parsed, err)
	}
	for _, invalid := range []string{`{}`, `{"core_lines":0}`, `null`} {
		if _, err := readLineBudget([]byte(invalid)); err == nil {
			t.Fatal("accepted", invalid)
		}
	}
}
