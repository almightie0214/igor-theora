package flow

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

type analysisCrashInput struct {
	Path    string
	Command RequestConflictAnalysisCommand
}

func TestConflictAnalysisProcessCrash(t *testing.T) {
	if path := os.Getenv("FLOW_ANALYSIS_CRASH_INPUT"); path != "" {
		analysisCrashChild(t, path)
		return
	}
	for _, phase := range []string{"before", "after"} {
		t.Run(phase, func(t *testing.T) {
			r, c := analysisFixture(t)
			before := developmentCounts(t, r)
			var sequence int
			var name, path string
			if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
				t.Fatal(err)
			}
			input := filepath.Join(t.TempDir(), "analysis-crash.json")
			if err := os.WriteFile(input, canonicalJSON(analysisCrashInput{path, c}), 0600); err != nil {
				t.Fatal(err)
			}
			if err := r.store.db.Close(); err != nil {
				t.Fatal(err)
			}
			command := exec.Command(os.Args[0], "-test.run=^TestConflictAnalysisProcessCrash$")
			command.Env = append(os.Environ(), "FLOW_ANALYSIS_CRASH_INPUT="+input, "FLOW_ANALYSIS_CRASH_PHASE="+phase)
			output, err := command.CombinedOutput()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 73 {
				t.Fatalf("crash not reached: %v %s", err, output)
			}
			reopened, err := Open(context.Background(), fileDatabase(t, path))
			if err != nil {
				t.Fatal(err)
			}
			assertAnalysisCrashRecovery(t, reopened, c, phase, before)
		})
	}
}

func assertAnalysisCrashRecovery(t *testing.T, r Root, c RequestConflictAnalysisCommand, phase string, before []int) {
	t.Helper()
	if phase == "before" {
		if !reflect.DeepEqual(before, developmentCounts(t, r)) {
			t.Fatal("crash left partial graph")
		}
		if _, err := r.QueryConflictAnalysis(context.Background(), c.Project, c.Notification); err == nil {
			t.Fatal("uncommitted analysis visible")
		}
		return
	}
	receipt, err := r.RequestConflictAnalysis(context.Background(), c)
	if err != nil || receipt.Node == "" {
		t.Fatal(receipt, err)
	}
	out, err := r.QueryConflictAnalysis(context.Background(), c.Project, c.Notification)
	if err != nil || out.State != NodePending || out.Receipt != receipt {
		t.Fatal(out, err)
	}
}

func analysisCrashChild(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var input analysisCrashInput
	if err := json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, input.Path))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := r.store.connection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := input.Command
	semantic := c
	semantic.CommandID = ""
	out, err := admitConflictAnalysis(ctx, tx, c, commandDigest("conflict_analysis_admission", semantic), 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := persistCommand(ctx, tx, c.Project, c.CommandID, string(out.Node), "", commandDigest("conflict_analysis", c), out); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("FLOW_ANALYSIS_CRASH_PHASE") == "after" {
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	// Bypass deferred rollback/close to exercise SQLite crash recovery.
	os.Exit(73)
}
