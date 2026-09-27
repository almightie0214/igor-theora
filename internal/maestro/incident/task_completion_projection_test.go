package incident

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestTaskCompletionProjectionExposesDeliveryWaitAndReceipt(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	history := &investigationPeer{item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "a", Run: "historical", Incident: "historical"}}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), history, "p"); err != nil {
		t.Fatal(err)
	}
	before, err := store.Incidents.QueryProject(t.Context(), "p")
	if err != nil || len(before) != 1 {
		t.Fatal(before, err)
	}
	item := completionItem("a")
	item.Observation.Path.Reference = item.Command.PathReference
	item.Observation.Kind = flow.CompletionRecovery
	item.Owner, item.Reason, item.WakeCondition = "maestro", "completion_recovery_ready", "deliver command"
	peer := &completionPeer{items: []flow.TaskCompletionRecoveryItem{item}, deliveries: map[string]int{}, outcomes: map[string]flow.TaskCompletionRecoveryDelivery{"a": {Owner: "flow", Reason: "unknown source operation", WakeCondition: "exact operation receipt reconciled"}}}
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	projection := requireCompletionProjection(t, store.Incidents)
	want := Observation{Kind: "task_completion", Identity: item.Command.PathReference, Source: item.Command.SourceRun, Goal: "g", Task: "a", NextOwner: "flow", State: "waiting", DecisionState: "waiting", DecisionReason: "unknown source operation", WakeCondition: "exact operation receipt reconciled"}
	if !reflect.DeepEqual(projection, want) {
		t.Fatal("delivery wait hidden", projection)
	}
	assertCompletionProjectionUnchanged(t, store, peer, projection)
	peer.outcomes["a"] = flow.TaskCompletionRecoveryDelivery{Receipt: &flow.TaskCompletionRecoveryReceipt{Kind: "task_completion_restart", Reference: item.Command.PathReference, SourceRun: item.Command.SourceRun}}
	peer.items = nil // Flow notification vanished after commit; pending delivery still drains.
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	projection = requireCompletionProjection(t, store.Incidents)
	if projection.State != "recovery_applied" || projection.DecisionState != "applied" || projection.NextOwner != "flow" {
		t.Fatal("receipt fabricated Task success", projection)
	}
	after, err := store.Incidents.QueryProject(t.Context(), "p")
	if err != nil || len(after) != 2 || !reflect.DeepEqual(before[0], after[0]) {
		t.Fatal("investigation history replaced", after, err)
	}
}

func requireCompletionProjection(t *testing.T, incidents *ConflictIncidents) Observation {
	t.Helper()
	items, err := incidents.QueryProject(t.Context(), "p")
	if err != nil {
		t.Fatal(err)
	}
	var matches []Observation
	for _, item := range items {
		if item.Kind == "task_completion" {
			matches = append(matches, item)
		}
	}
	if len(matches) != 1 {
		t.Fatal("completion observation missing or duplicated", matches)
	}
	raw, _ := json.Marshal(matches[0])
	if strings.Contains(string(raw), "CommandID") || strings.Contains(string(raw), "OwnerEvidence") {
		t.Fatal("private command leaked", string(raw))
	}
	return matches[0]
}

func assertCompletionProjectionUnchanged(t *testing.T, store *ProcessStore, peer *completionPeer, want Observation) {
	t.Helper()
	_, err := store.db.Exec(`CREATE TRIGGER completion_observation_noop BEFORE UPDATE ON maestro_task_completion BEGIN SELECT RAISE(ABORT,'unchanged observation update'); END;
 CREATE TRIGGER completion_outcome_noop BEFORE UPDATE ON maestro_task_completion_commands BEGIN SELECT RAISE(ABORT,'unchanged delivery update'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
			t.Fatal(err)
		}
		if got := requireCompletionProjection(t, store.Incidents); !reflect.DeepEqual(got, want) {
			t.Fatal(got, want)
		}
	}
	if _, err = store.db.Exec(`DROP TRIGGER completion_observation_noop; DROP TRIGGER completion_outcome_noop;`); err != nil {
		t.Fatal(err)
	}
}

func TestTaskCompletionProjectionKeepsCurrentFlowWait(t *testing.T) {
	item := completionItem("a")
	item.Observation.Path.Reference = item.Command.PathReference
	item.Observation.Kind = flow.CompletionWait
	item.Owner, item.Reason, item.WakeCondition = "flow", "execution_held", "operator changes hold"
	delivery := flow.TaskCompletionRecoveryDelivery{Owner: "studio", Reason: "old account wait", WakeCondition: "old authority"}
	got := taskCompletionObservation(item, item.Command, &delivery)
	if got.DecisionReason != "execution_held" || got.WakeCondition != "operator changes hold" || got.NextOwner != "flow" {
		t.Fatal("historical delivery overrode current owner", got)
	}
}

func TestTaskCompletionProjectionKeepsNewOwnerWaitAfterAppliedRecovery(t *testing.T) {
	item := completionItem("a")
	sealed := item.Command
	item.Observation.Path.Reference = sealed.PathReference
	item.Observation.Kind = flow.CompletionRecovery
	item.Command = nil
	item.Owner, item.Reason, item.WakeCondition = "studio", "studio_budget_exhausted", "approved budget changes"
	delivery := flow.TaskCompletionRecoveryDelivery{Receipt: &flow.TaskCompletionRecoveryReceipt{Reference: sealed.PathReference, SourceRun: sealed.SourceRun}}
	got := taskCompletionObservation(item, sealed, &delivery)
	if got.NextOwner != "studio" || got.DecisionReason != item.Reason || got.State != "completion_recovery" {
		t.Fatal("old receipt concealed new recovery wait", got)
	}
}
