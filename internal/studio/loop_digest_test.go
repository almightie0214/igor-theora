package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"testing"
)

func assertCanonicalLoopOutput(t *testing.T, got LoopResult, output *LoopOutput) {
	t.Helper()
	wantBytes, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	var wantDigest [32]byte
	if output != nil {
		wantDigest = sha256.Sum256(wantBytes)
	}
	raw, err := json.Marshal(got.Output)
	if err != nil || string(raw) != string(wantBytes) || got.OutputDigest != wantDigest {
		t.Fatalf("noncanonical output: %s digest %x: %v", raw, got.OutputDigest, err)
	}
}

func TestLoopDigestSettlementReplay(t *testing.T) {
	for _, output := range []*LoopOutput{
		{Contract: "findings_and_verdict", Summary: "reviewed <\"\n", Verdict: "fail", Findings: []string{reviewFindingSample}},
		{Contract: "findings_and_verdict", Summary: "reviewed", Verdict: "pass", Findings: []string{}},
		{Contract: "implementation_result", Summary: "implemented", Reference: "artifact-1"},
		nil,
	} {
		name := "absent"
		if output != nil {
			name = output.Contract + output.Verdict
		}
		t.Run(name, func(t *testing.T) {
			s, c, _ := loopFixture(t)
			ctx := context.Background()
			r, fresh, err := s.beginLoop(ctx, c)
			if err != nil || !fresh {
				t.Fatalf("begin: %v %v", fresh, err)
			}
			r.Run, r.Output, r.Outcome = c.Run, output, "completed"
			r.OutputDigest = sha256.Sum256([]byte("stale"))
			if output == nil {
				r.Outcome = "interrupted"
			}
			if err = s.saveLoop(ctx, &r); err != nil {
				t.Fatal(err)
			}
			assertCanonicalLoopOutput(t, r, output)
			var stored []byte
			if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			var saved LoopResult
			if err = json.Unmarshal(stored, &saved); err != nil {
				t.Fatal(err)
			}
			reopened, err := OpenStore(ctx, s.db)
			if err != nil {
				t.Fatal(err)
			}
			replay, fresh, err := reopened.beginLoop(ctx, c)
			if err != nil || fresh {
				t.Fatalf("replay: %v %v", fresh, err)
			}
			for _, got := range []LoopResult{saved, replay} {
				assertCanonicalLoopOutput(t, got, output)
				if !reflect.DeepEqual(got, r) {
					t.Fatalf("canonical result changed: %+v", got)
				}
			}
		})
	}
}
