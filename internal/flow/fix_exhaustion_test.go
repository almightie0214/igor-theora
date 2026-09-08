package flow

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestFixRoundExhaustionPreservesCheckpointAndFindings(t *testing.T) {
	b := developmentSettlementBundle()
	b.Tasks[0].Graph.Development.Policy.MaxRounds = 1
	r, c := startDevelopmentSettlement(t, b)
	c.Checkpoint = []byte("exact review checkpoint")
	c.RemainingWork = "confirmed finding requires repair"
	ctx := context.Background()
	receipt, err := r.SettleDevelopment(ctx, c, developmentApplication(t, r, c))
	if err != nil || receipt.Expansion.ParkReason != "round_exhausted" || len(receipt.Expansion.AddNodes) != 0 {
		t.Fatal(receipt, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	var raw, checkpoint []byte
	if err := r.store.db.QueryRow(`SELECT result,checkpoint FROM flow_runs WHERE project=? AND id=?`, c.Project, c.RunID).Scan(&raw, &checkpoint); err != nil {
		t.Fatal(err)
	}
	var sealed SettleCommand
	if json.Unmarshal(raw, &sealed) != nil || !reflect.DeepEqual(canonicalResult(sealed).Outputs, canonicalResult(c).Outputs) || string(checkpoint) != string(c.Checkpoint) || sealed.RemainingWork != c.RemainingWork {
		t.Fatal("exhaustion evidence lost")
	}
}
