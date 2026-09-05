package flow

import (
	"context"
	"errors"
	"testing"
)

func TestSettlementRejectsMalformedTextFields(t *testing.T) {
	bad := string([]byte{0xff})
	changes := map[string]func(*SettleCommand){
		"project":   func(c *SettleCommand) { c.Project = ProjectKey(bad) },
		"command":   func(c *SettleCommand) { c.CommandID = bad },
		"run":       func(c *SettleCommand) { c.RunID = bad },
		"token":     func(c *SettleCommand) { c.ClaimToken = bad },
		"result":    func(c *SettleCommand) { c.ResultID = bad },
		"class":     func(c *SettleCommand) { c.Class = bad },
		"outcome":   func(c *SettleCommand) { c.Outcome = bad },
		"effect":    func(c *SettleCommand) { c.EffectState = bad },
		"replay":    func(c *SettleCommand) { c.ReplayClass = ReplayClass(bad) },
		"remaining": func(c *SettleCommand) { c.RemainingWork = bad },
		"budget":    func(c *SettleCommand) { c.BudgetEvidence = bad },
		"port":      func(c *SettleCommand) { c.Outputs[0].Port = bad },
		"type":      func(c *SettleCommand) { c.Outputs[0].Type = bad },
		"source":    func(c *SettleCommand) { c.Outputs[0].Sources = []string{bad} },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			r, q := settlementFixture(t)
			c := successResult(q)
			change(&c)
			if _, err := r.Settle(context.Background(), c); !errors.Is(err, ErrInvalidResult) {
				t.Fatal(err)
			}
			assertUnsettled(t, r, q)
		})
	}
}

func TestSettlementReplayRejectsMalformedUTF8(t *testing.T) {
	for _, field := range []string{"remaining_work", "budget_evidence"} {
		t.Run(field, func(t *testing.T) {
			ctx := context.Background()
			r, q := settlementFixture(t)
			c := successResult(q)
			setText := func(value string) {
				if field == "remaining_work" {
					c.RemainingWork = value
				} else {
					c.BudgetEvidence = value
				}
			}
			setText("\ufffd")
			first, err := r.Settle(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(ctx, r.store.db)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{c.CommandID, "new-command"} {
				c.CommandID = id
				setText(string([]byte{0xff}))
				if _, err := reopened.Settle(ctx, c); !errors.Is(err, ErrInvalidResult) {
					t.Fatalf("%s malformed replay: %v", id, err)
				}
				// Rejection must not consume the command identity; valid replay remains
				// available without a live runtime, for both receipt lookup paths.
				setText("\ufffd")
				got, err := reopened.Settle(ctx, c)
				if err != nil || got.RunID != first.RunID {
					t.Fatalf("%s valid replay: %+v %v", id, got, err)
				}
			}
		})
	}
}
