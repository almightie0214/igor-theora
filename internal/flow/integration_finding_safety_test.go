package flow

import (
	"context"
	"reflect"
	"testing"
)

func TestIntegrationFindingReleaseRollsBackWithResult(t *testing.T) {
	for _, stage := range []DevelopmentStage{DevelopmentGate, DevelopmentReview} {
		t.Run(string(stage), func(t *testing.T) {
			t.Run("repair", func(t *testing.T) {
				r, result := integrationFindingFixture(t, stage)
				app := developmentApplication(t, r, result)
				before := developmentCounts(t, r)
				queue, err := r.QueryIntegrationQueue(context.Background(), "repo/main")
				if err != nil {
					t.Fatal(err)
				}
				findingSQL(t, r, `CREATE TRIGGER fail_finding BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'result-%' BEGIN SELECT RAISE(ABORT,'injected'); END`)
				if _, err := r.SettleDevelopment(context.Background(), result, app); err == nil {
					t.Fatal("missing rollback")
				}
				after, err := r.QueryIntegrationQueue(context.Background(), "repo/main")
				if err != nil || !reflect.DeepEqual(queue, after) {
					t.Fatal("partial result/graph/reservation", after, err)
				}
				assertDevelopmentObservationDelta(t, r, result, before)
				var releases int
				if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_releases").Scan(&releases); err != nil || releases != 0 {
					t.Fatal(releases, err)
				}
				findingSQL(t, r, "DROP TRIGGER fail_finding")
				if _, err := r.SettleDevelopment(context.Background(), result, app); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

func TestIntegrationFindingReleasePreservesUnknownIntent(t *testing.T) {
	r, result := integrationFindingFixture(t, DevelopmentReview)
	app := developmentApplication(t, r, result)
	// Retained unresolved intent is deliberately a storage fixture: ordinary
	// admission cannot publish this finding. Joining may release scheduling
	// ownership but must preserve the exact unresolved intent bytes.
	findingSQL(t, r, `INSERT INTO flow_integration_intents(identity,reservation,project,run_id,state,evidence) SELECT 'retained',q.identity,q.project,r.id,'unknown','retained-evidence' FROM flow_integration_queue q JOIN flow_execution_records r ON r.project=q.project WHERE json_extract(r.origin,'$.WorkUnit') LIKE '%/seed'`)
	if _, err := r.SettleDevelopment(context.Background(), result, app); err != nil {
		t.Fatal(err)
	}
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo/main")
	if err != nil || queue[0].Reserved {
		t.Fatal(queue, err)
	}
	var evidence, state string
	if err := r.store.db.QueryRow("SELECT evidence,state FROM flow_integration_intents WHERE identity='retained'").Scan(&evidence, &state); err != nil || evidence != "retained-evidence" || state != "unknown" {
		t.Fatal(evidence, state, err)
	}
}

func findingSQL(t *testing.T, r Root, statement string) {
	t.Helper()
	if _, err := r.store.db.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationFindingUnknownSourceKeepsReservation(t *testing.T) {
	r, result := integrationFindingFixture(t, DevelopmentReview)
	result.Class, result.EffectState, result.Outputs = "effect_unknown", "unknown", nil
	result.ReviewIntegration, result.Outcome = nil, ""
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo/main")
	if err != nil || len(queue) != 1 || !queue[0].Reserved {
		t.Fatal(queue, err)
	}
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: result.Project, RunID: result.RunID}) {
		t.Fatal("unknown history recreated writer")
	}
	var class string
	if err := r.store.db.QueryRow(`SELECT json_extract(result,'$.Class') FROM flow_execution_observations WHERE project=? AND run_id=?`, result.Project, result.RunID).Scan(&class); err != nil || class != "effect_unknown" {
		t.Fatal("unknown history changed", class, err)
	}
}
