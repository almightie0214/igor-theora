package flow

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type repairCrashInput struct {
	Path    string
	Command ConflictRepairCommand
}

func TestConflictRepairProcessCrash(t *testing.T) {
	if path := os.Getenv("FLOW_REPAIR_CRASH_INPUT"); path != "" {
		repairCrashChild(t, path)
		return
	}
	for _, phase := range []string{"before", "after"} {
		t.Run(phase, func(t *testing.T) {
			r, c := repairFixture(t, ConflictIsolatedFixer)
			c = repairAssignment(t, r, c)
			before := developmentCounts(t, r)
			var sequence int
			var name, path string
			if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
				t.Fatal(err)
			}
			input := filepath.Join(t.TempDir(), "repair-crash.json")
			if err := os.WriteFile(input, canonicalJSON(repairCrashInput{path, c}), 0600); err != nil {
				t.Fatal(err)
			}
			if err := r.store.db.Close(); err != nil {
				t.Fatal(err)
			}
			command := exec.Command(os.Args[0], "-test.run=^TestConflictRepairProcessCrash$")
			command.Env = append(os.Environ(), "FLOW_REPAIR_CRASH_INPUT="+input, "FLOW_REPAIR_CRASH_PHASE="+phase)
			output, err := command.CombinedOutput()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 73 {
				t.Fatalf("crash not reached: %v %s", err, output)
			}
			reopened, err := Open(context.Background(), fileDatabase(t, path))
			if err != nil {
				t.Fatal(err)
			}
			assertRepairCrashRecovery(t, reopened, c, phase, before)
		})
	}
}

func assertRepairCrashRecovery(t *testing.T, r Root, c ConflictRepairCommand, phase string, before []int) {
	t.Helper()
	ctx := context.Background()
	if phase == "before" && !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("crash left partial graph")
	}
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 8, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	first, err := r.ApplyConflictRepair(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.ApplyConflictRepair(ctx, c)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal(again, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "crash-repair-claim"})
	if err != nil || claim.Request == nil || claim.Request.Node != first.Nodes[0] {
		t.Fatal(claim, err)
	}
	duplicate, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "crash-repair-duplicate"})
	if err != nil || duplicate.Request != nil {
		t.Fatal(duplicate, err)
	}
}

func repairCrashChild(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var input repairCrashInput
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
	out, err := applyConflictRepair(ctx, tx, c, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := persistCommand(ctx, tx, c.Project, c.CommandID, c.Notification, "", commandDigest("conflict_repair", c), out); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("FLOW_REPAIR_CRASH_PHASE") == "after" {
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	// Bypass deferred rollback/close to exercise the durable transaction boundary.
	os.Exit(73)
}
