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

type developmentCrashInput struct {
	Path        string
	Result      SettleCommand
	Application DevelopmentExpansionApplication
}

func TestDevelopmentSettlementProcessCrash(t *testing.T) {
	if path := os.Getenv("FLOW_EXPANSION_CRASH_INPUT"); path != "" {
		developmentCrashChild(t, path)
		return
	}
	for _, phase := range []string{"before", "after"} {
		t.Run(phase, func(t *testing.T) {
			r, c := developmentSettlementFixture(t)
			a := developmentApplication(t, r, c)
			if _, err := r.ObserveExecution(t.Context(), c); err != nil {
				t.Fatal(err)
			}
			before := developmentCounts(t, r)
			var sequence int
			var name, path string
			if err := r.store.db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &path); err != nil {
				t.Fatal(err)
			}
			input := filepath.Join(t.TempDir(), "crash.json")
			if err := os.WriteFile(input, canonicalJSON(developmentCrashInput{path, c, a}), 0600); err != nil {
				t.Fatal(err)
			}
			if err := r.store.db.Close(); err != nil {
				t.Fatal(err)
			}
			command := exec.Command(os.Args[0], "-test.run=^TestDevelopmentSettlementProcessCrash$")
			command.Env = append(os.Environ(), "FLOW_EXPANSION_CRASH_INPUT="+input, "FLOW_EXPANSION_CRASH_PHASE="+phase)
			output, err := command.CombinedOutput()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 73 {
				t.Fatalf("child did not reach crash: %v %s", err, output)
			}
			reopened, err := Open(context.Background(), fileDatabase(t, path))
			if err != nil {
				t.Fatal(err)
			}
			if phase == "before" {
				if counts := developmentCounts(t, reopened); !reflect.DeepEqual(before, counts) {
					t.Fatalf("crash partial write: %v -> %v", before, counts)
				}
				var state string
				if err := reopened.store.db.QueryRow("SELECT state FROM flow_runs WHERE id=?", c.RunID).Scan(&state); err != nil || state != "observed" {
					t.Fatalf("crash source: %s %v", state, err)
				}
			} else {
				receipt, err := reopened.SettleDevelopment(context.Background(), c, a)
				if err != nil || receipt.Expansion == nil || receipt.Expansion.Identity != a.Plan.Identity {
					t.Fatalf("lost response replay: %+v %v", receipt, err)
				}
			}
		})
	}
}

func developmentCrashChild(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var input developmentCrashInput
	if err = json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r, err := Open(ctx, fileDatabase(t, input.Path))
	if err != nil {
		t.Fatal(err)
	}
	// Restore only the persisted owner's fencing values in this fault-injection
	// process. No new epoch/recovery is started while simulating the original write.
	r.store.runtime.epoch = input.Result.Epoch
	r.store.runtime.policy.Capacity = 1
	r.store.runtime.policy.Now = time.Now
	r.store.runtime.deadlines = map[string]time.Time{input.Result.RunID: time.Now().Add(time.Minute)}
	conn, err := r.store.connection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	digest := commandDigest("result", canonicalResult(input.Result))
	if _, _, err = r.store.settleFreshResult(ctx, tx, input.Result, &input.Application, digest); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("FLOW_EXPANSION_CRASH_PHASE") == "after" {
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	// Deliberately bypass Rollback/Close/defer to exercise SQLite crash recovery.
	os.Exit(73)
}
