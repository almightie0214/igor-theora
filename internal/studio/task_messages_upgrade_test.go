package studio

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/schemacheck"
)

// Exact changed schema blobs from cb32e6f42f8b8de68c7f835f949d2e506f56d9aa.
// They are rejection fixtures, not a supported compatibility or migration path.
//
//go:embed testdata/task-input-predecessor/lane_messages.sql
var predecessorLaneMessageSchema string

//go:embed testdata/task-input-predecessor/manifest.sql
var predecessorManifestSchema string

func TestTaskMessagePredecessorOpenRejectsWithoutChangingHistory(t *testing.T) {
	db, old, schema := predecessorTaskInputStore(t)
	loop := seedPredecessorTaskHistory(t, old)
	old.Shutdown()
	before := taskInputDatabaseImage(t, db)
	for attempt := 0; attempt < 2; attempt++ {
		current, err := OpenStore(t.Context(), db)
		if err == nil || current != nil {
			t.Fatal("predecessor schema silently upgraded", current, err)
		}
		if after := taskInputDatabaseImage(t, db); !reflect.DeepEqual(before, after) {
			t.Fatal("rejected opening changed schema, history, boundaries, accounting or unknown effects")
		}
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		err = schemacheck.New(schema).Verify(t.Context(), tx)
		_ = tx.Rollback()
		if err != nil {
			t.Fatal("rejected opening invalidated predecessor storage contract", err)
		}
	}
	if _, err := db.Exec(`UPDATE studio_runs SET admission='changed' WHERE run_id=?`, loop.Run); err == nil {
		t.Fatal("immutable Run protection was lost")
	}
	if _, err := db.Exec(`DELETE FROM studio_http_intents WHERE dispatch='original-dispatch'`); err == nil {
		t.Fatal("unknown dispatch protection was lost")
	}
}

// Seed historical owner records without claiming the current OpenStore accepts them.
func seedPredecessorTaskHistory(t *testing.T, old *Store) LoopCommand {
	t.Helper()
	manifest, err := admitSessionFixture(old, t.Context(), manifestFixture(t, old))
	if err != nil {
		t.Fatal(err)
	}
	loop := LoopCommand{Lane: manifest.Admission.Lane, Run: manifest.ID}
	result, _, err := old.beginLoop(t.Context(), loop)
	if err != nil {
		t.Fatal(err)
	}
	budget := *result.Budget
	budget.InputTokens, budget.OutputTokens, budget.CostNanoUSD = 37, 19, 12345
	budget.Unsettled = []string{"original-invocation"}
	budget.UnsettledEffects = []string{"original-dispatch"}
	if err = old.recordBudget(t.Context(), loop.Run, budget); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"waiting", "invocation_received", "rejected"} {
		entry, err := old.Append(t.Context(), AppendCommand{Lane: loop.Lane, Command: "historical-" + state, Visibility: Private, Body: "Original instruction: " + state})
		if err != nil {
			t.Fatal(err)
		}
		invocation, reason := "", ""
		if state == "invocation_received" {
			invocation = "original-invocation"
		}
		if state == "rejected" {
			reason = "run_closed"
		}
		_, err = old.db.Exec(`INSERT INTO studio_lane_messages(sequence,run_id,command,kind,state,invocation,reason) VALUES(?,?,?,'note',?,?,?)`, entry.Sequence, loop.Run, "historical-"+state, state, invocation, reason)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = old.db.Exec(`INSERT INTO studio_message_boundaries(run_id,invocation) VALUES(?, 'original-invocation'), (?, 'fixed-empty-invocation')`, loop.Run, loop.Run); err != nil {
		t.Fatal(err)
	}
	if _, err = old.db.Exec(`INSERT INTO studio_http_intents(dispatch,owner,selection,evidence) VALUES('original-dispatch',(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),'original-selection','{"effect":"unknown"}')`, loop.Run); err != nil {
		t.Fatal(err)
	}
	return loop
}

func predecessorTaskInputStore(t *testing.T) (*sql.DB, *Store, string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "predecessor.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// All other Studio schema declarations are unchanged at this feature boundary.
	schema := schemaSQL + predecessorManifestSchema + accountsSchemaSQL + rotationSchemaSQL + dispatchSchemaSQL + toolsSchemaSQL + processSchemaSQL + continuationSchemaSQL + loopSchemaSQL + progressSchemaSQL + budgetSchemaSQL + observationSchemaSQL + predecessorLaneMessageSchema + tokenSupervisionSchema + processDelegationSchema + temporaryToolSchema + logTimeSchema + runLogObservationSchema + implementationFinalizationSchema + learningCandidateSchemaSQL + toolConsumptionSchema + activeWorkSchema + projectSourceSchemaSQL + retrievalObservationSchemaSQL + contextPagingSchemaSQL + currentExecutionSchema + sessionSchema + preservedSourceSchema
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	return db, &Store{db: db, subscriptions: make(map[*RunLogSubscription]struct{})}, schema
}

// Compare every schema declaration and table row, including SQLite sequences;
// absence of a new inbox/target table is not enough to prove rollback safety.
func taskInputDatabaseImage(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	image := make(map[string][]string)
	tables := []string{"sqlite_master"}
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	for _, name := range tables {
		rows, err := db.Query(`SELECT * FROM "` + strings.ReplaceAll(name, `"`, `""`) + `"`)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			values, refs := make([]any, len(columns)), make([]any, len(columns))
			for i := range values {
				refs[i] = &values[i]
			}
			if err = rows.Scan(refs...); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(values)
			if err != nil {
				t.Fatal(err)
			}
			image[name] = append(image[name], string(raw))
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rows.Close()
		sort.Strings(image[name])
	}
	return image
}
