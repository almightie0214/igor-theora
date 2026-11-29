package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseGateIgnoredKeys(t *testing.T) {
	t.Parallel()
	t.Run("ignored_keys", parallelFixtureBubble(checkGateIgnoredKeysCandidate))
	t.Run("merged_tree_ignored_keys", parallelFixtureBubble(checkGateIgnoredKeysMerged))
	t.Run("no_ignored_keys", parallelFixtureBubble(checkGateIgnoredKeysClean))
}

func checkGateIgnoredKeysCandidate(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{
		"theora.gate.json": `{"unread":true,"commands":[{"argv":["fixture","pass"],"extra":1}]}`,
	})
	f.moveMain(f.base)
	f.done()
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" {
		t.Fatalf("gate runs = %+v", gates)
	}
	want := "ignored unknown key in theora.gate.json: unread\n" +
		"ignored unknown key in theora.gate.json: commands[0].extra\n" +
		gatePassSummaryLine(gates[0].ID)
	if got := gateRunOutput(t, gates[0]); got != want {
		t.Fatalf("gate output = %q; want %q", got, want)
	}
}

func checkGateIgnoredKeysMerged(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{
		"theora.gate.json": `{"base_extra":1,"commands":[["fixture","pass"]]}`,
	})
	f.moveMain(f.base)
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{
			"upstream.txt":     "moved\n",
			"theora.gate.json": `{"head_extra":1,"commands":[["fixture","pass"]]}`,
		}))
		return passReview(), nil
	})
	f.done()
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 2 || gates[0].Status != "succeeded" || gates[1].Status != "succeeded" {
		t.Fatalf("gate runs = %+v", gates)
	}
	wantCand := "ignored unknown key in theora.gate.json: base_extra\n" + gatePassSummaryLine(gates[0].ID)
	wantMerged := "ignored unknown key in theora.gate.json: head_extra\n" + gatePassSummaryLine(gates[1].ID)
	if got := gateRunOutput(t, gates[0]); got != wantCand {
		t.Fatalf("candidate gate output = %q; want %q", got, wantCand)
	}
	if got := gateRunOutput(t, gates[1]); got != wantMerged {
		t.Fatalf("merged gate output = %q; want %q", got, wantMerged)
	}
}

func checkGateIgnoredKeysClean(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.done()
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" {
		t.Fatalf("gate runs = %+v", gates)
	}
	out := gateRunOutput(t, gates[0])
	want := gatePassSummaryLine(gates[0].ID)
	if strings.Contains(out, "ignored unknown key in theora.gate.json:") || out != want {
		t.Fatalf("clean gate output = %q; want %q", out, want)
	}
}

func gatePassSummaryLine(runID int64) string {
	return fmt.Sprintf("[\"fixture\" \"pass\"]: exit 0; stdout 12 bytes; stderr 0 bytes; read_output \"gate-%d-1\"\n", runID)
}

func gateRunOutput(t *testing.T, run store.Run) string {
	t.Helper()
	var result struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatalf("decode gate result %q: %v", run.Result, err)
	}
	return result.Output
}
