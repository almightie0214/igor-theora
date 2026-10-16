package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2ERetryWithUnavailableSalvagePatch(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "directory"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.deps.Limits.MaxAttempts, f.deps.Limits.MaxFixRounds = 1, 1
			f.setGate(childArgs("content", "t1.txt", "corrected\n"))
			f.e = New(f.deps)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return writeSubmit("t1.txt", "broken\n"), nil
				}
				requireText(t, req.Items[0].Text, "# Previous attempt", "Failure: gate_failed", "Summary: Implement task", "gate expected corrected content")
				if strings.Contains(req.Items[0].Text, "+broken") {
					t.Error("unavailable salvage patch was carried forward")
				}
				return writeSubmit("t1.txt", "corrected\n"), nil
			})
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			failed := runsAt(f.runs("t1"), "gate")[0]
			var result struct {
				SalvagePatch string `json:"salvage_patch"`
			}
			if err := json.Unmarshal([]byte(failed.Result), &result); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(result.SalvagePatch); err != nil {
				t.Fatal(err)
			}
			if mode == "directory" {
				if err := os.Mkdir(result.SalvagePatch, 0700); err != nil {
					t.Fatal(err)
				}
			}
			f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
			f.done()
			if f.provider.count("t1/implementer") != 2 || f.task("t1").Attempt != 1 {
				t.Fatalf("retry did not complete directly: %+v", f.task("t1"))
			}
			for _, run := range runsAt(f.runs("t1"), "prepare") {
				if run.Status != "succeeded" {
					t.Errorf("prepare failed for unavailable patch: %+v", run)
				}
			}
			requireText(t, f.log.String(), `"level":"WARN"`, `"task":"g1/t1"`, fmt.Sprintf(`"run":%d`, failed.ID), `"stage":"gate"`, "previous salvage patch unavailable")
			if strings.TrimSpace(f.fileAt(f.remoteHead(), "t1.txt")) != "corrected" {
				t.Error("retry did not merge the corrected candidate")
			}
		})
	}
}

func TestHistoryExcludesNonConsumingFailures(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.Interrupted, graph.ProviderUnavailable, graph.ProviderRejected, graph.NeedsInput} {
		for _, prior := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/prior=%t", kind, prior), func(t *testing.T) {
				t.Parallel()
				f := newFixture(t, oneTask(), nil)
				if prior {
					addHistoryRun(t, f, "implement", graph.ToolDenied, `{"summary":"Original implementation failure"}`)
				}
				id := addHistoryRun(t, f, "implement", kind, `{"summary":"Non-consuming stop"}`)
				if kind == graph.NeedsInput {
					if err := f.db.AppendEvent(f.ctx, id, "note", `{"operator_answer":{"Question":"Which behavior?","Answer":"Use option A"}}`, f.clock.Now()); err != nil {
						t.Fatal(err)
					}
				}
				a := &attemptState{task: f.task("t1")}
				if err := f.e.history(f.ctx, a); err != nil {
					t.Fatal(err)
				}
				checkNonConsumingHistory(t, a, kind, prior)
			})
		}
	}
}

func checkNonConsumingHistory(t *testing.T, a *attemptState, kind graph.Failure, prior bool) {
	providerStop := kind == graph.ProviderUnavailable || kind == graph.ProviderRejected
	if !prior && providerStop {
		checkProviderHistory(t, a, kind)
		return
	}
	if !prior && a.packet.Previous != nil {
		t.Fatalf("non-consuming failure created previous attempt: %+v", a.packet.Previous)
	}
	if prior && (a.packet.Previous == nil || a.packet.Previous.Failure != string(graph.ToolDenied) || a.packet.Previous.Summary != "Original implementation failure") {
		t.Fatalf("non-consuming failure replaced actual failure: %+v", a.packet.Previous)
	}
	if kind == graph.NeedsInput && (a.packet.Operator == nil || a.packet.Operator.Answer != "Use option A") {
		t.Fatalf("operator answer lost: %+v", a.packet.Operator)
	}
}

func checkProviderHistory(t *testing.T, a *attemptState, kind graph.Failure) {
	previous := a.packet.Previous
	if previous == nil || previous.Failure != string(kind) || previous.Summary != "" || len(previous.Findings) != 0 {
		t.Fatalf("provider failure history: %+v", previous)
	}
}

func addHistoryRun(t *testing.T, f *fixture, stage string, kind graph.Failure, result string) int64 {
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: stage, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "failed", kind, result, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestHistoryBoundsGateOutput(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	report := gate.Report{}
	for i := 0; i < 900; i++ {
		report.Commands = append(report.Commands, gate.CommandResult{Argv: []string{"go", "build", "./..."}})
	}
	report.Commands = append(report.Commands, gate.CommandResult{Argv: []string{"go", "vet"}, ExitCode: 1, Stderr: []byte("final failure cause")})
	output := gate.Summary(report, 100, "", nil)
	data, err := json.Marshal(map[string]string{"output": output})
	if err != nil {
		t.Fatal(err)
	}
	addHistoryRun(t, f, "gate", graph.GateFailed, string(data))
	a := &attemptState{task: f.task("t1")}
	if err := f.e.history(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if len(output) <= 64<<10 || a.packet.Previous == nil || a.packet.Previous.GateOutput != output {
		t.Fatal("history changed an already bounded command summary")
	}
	notice := attemptNotice(2, "gate_failed", f.base, f.base, f.base, false, output, nil)
	if !strings.HasSuffix(notice, output) {
		t.Fatal("inherited attempt clipped the gate summary")
	}
	requireText(t, a.packet.Previous.GateOutput, "final failure cause", `read_output "gate-100-901"`)
}
