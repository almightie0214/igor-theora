package flow

import (
	"context"
	"errors"
	"testing"
)

func TestSettlementRejectsWithoutMutation(t *testing.T) {
	tests := []struct {
		name   string
		change func(*SettleCommand)
		want   error
	}{
		{"outcome", func(c *SettleCommand) { c.Outcome = "unknown" }, ErrInvalidResult},
		{"missing", func(c *SettleCommand) { c.Outputs = nil }, ErrInvalidResult},
		{"duplicate", func(c *SettleCommand) { c.Outputs = append(c.Outputs, c.Outputs[0]) }, ErrInvalidResult},
		{"port", func(c *SettleCommand) { c.Outputs[0].Port = "unknown" }, ErrInvalidResult},
		{"type", func(c *SettleCommand) { c.Outputs[0].Type = "other" }, ErrInvalidResult},
		{"digest", func(c *SettleCommand) { c.Outputs[0].Digest[0]++ }, ErrInvalidResult},
		{"size", func(c *SettleCommand) { c.Outputs[0].Payload = make([]byte, 1048577) }, ErrInvalidResult},
		{"lineage", func(c *SettleCommand) { c.Outputs[0].Sources = []string{"other-project-artifact"} }, ErrInvalidResult},
		{"class", func(c *SettleCommand) { c.Class = "unrecognized" }, ErrUnsupportedResult},
		{"effect", func(c *SettleCommand) { c.EffectState = "unrecognized" }, ErrInvalidResult},
		{"epoch", func(c *SettleCommand) { c.Epoch++ }, ErrStaleRun},
		{"token", func(c *SettleCommand) { c.ClaimToken = "wrong" }, ErrStaleRun},
		{"project", func(c *SettleCommand) { c.Project = "other" }, ErrStaleRun},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, q := settlementFixture(t)
			c := successResult(q)
			tt.change(&c)
			if _, err := r.Settle(context.Background(), c); !errors.Is(err, tt.want) {
				t.Fatalf("got %v want %v", err, tt.want)
			}
			if tt.name == "epoch" || tt.name == "token" || tt.name == "project" {
				assertUnsettled(t, r, q)
			} else {
				assertObserved(t, r, q)
			}
		})
	}
}
func assertUnsettled(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id=?", q.RunID).Scan(&state); err != nil || state != "running" {
		t.Fatalf("%s %v", state, err)
	}
	for table, want := range map[string]int{"flow_artifacts": 0, "flow_claims": 1, "flow_receipts": 3, "flow_events": 3} {
		var count int
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != want {
			t.Fatalf("%s %d %v", table, count, err)
		}
	}
}
func assertObserved(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id=?", q.RunID).Scan(&state); err != nil || state != "observed" {
		t.Fatalf("%s %v", state, err)
	}
	for table, want := range map[string]int{"flow_artifacts": 0, "flow_claims": 0, "flow_receipts": 3, "flow_events": 3, "flow_execution_observations": 1} {
		var count int
		if err := r.store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != want {
			t.Fatalf("%s %d %v", table, count, err)
		}
	}
}
func TestSettlementRollbackAndReplay(t *testing.T) {
	ctx := context.Background()
	r, q := settlementFixture(t)
	c := successResult(q)
	if _, err := r.store.db.Exec("CREATE TRIGGER reject_settlement BEFORE INSERT ON flow_receipts WHEN NEW.command_id='settle' BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Settle(ctx, c); err == nil {
		t.Fatal("injected failure accepted")
	}
	assertObserved(t, r, q)
	if _, err := r.store.db.Exec("DROP TRIGGER reject_settlement"); err != nil {
		t.Fatal(err)
	}
	first, err := r.Settle(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	second, err := reopened.Settle(ctx, c)
	if err != nil || second.RunID != first.RunID {
		t.Fatalf("%+v %v", second, err)
	}
	c.CommandID = "replay-another-command"
	if _, err := reopened.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Outcome = "right"
	if _, err := reopened.Settle(ctx, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	c = successResult(q)
	c.ResultID = "second"
	c.CommandID = "second"
	if _, err := r.Settle(ctx, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_artifacts").Scan(&count); err != nil || count != 1 {
		t.Fatalf("%d %v", count, err)
	}
}
