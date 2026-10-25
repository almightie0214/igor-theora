package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type affectedGate struct {
	f      *fixture
	report gate.Report
	calls  int
}

func (g *affectedGate) Run(ctx context.Context, dir string, args [][]string, opts gate.Options) (gate.Report, error) {
	g.calls++
	t, f := g.f.t, g.f
	if !reflect.DeepEqual(opts.Affected, []string{"select"}) || !reflect.DeepEqual(opts.ChangedFiles, []string{"t1.txt"}) || !reflect.DeepEqual(args, [][]string{{"check", "{affected}"}}) {
		t.Errorf("gate input args=%v options=%+v", args, opts)
	}
	if opts.Observe == nil {
		t.Fatal("no progress observer")
	}
	for i, command := range g.report.Commands {
		opts.Observe(gate.Progress{Step: i + 1, Steps: len(g.report.Commands), Argv: command.Argv})
		rows := runsAt(f.runs("t1"), "gate")
		if len(rows) != 1 || rows[0].Progress == "" {
			t.Error("gate progress was not published", rows)
		}
		opts.Observe(gate.Progress{Step: i + 1, Steps: len(g.report.Commands), Argv: command.Argv, Result: &command})
	}
	return g.report, nil
}

func caseAffectedAndProgress(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"selected", "empty", "selection failed"} {
		t.Run(mode, func(t *testing.T) { checkAffectedAndProgress(t, mode) })
	}
}

func affectedReport(mode string) gate.Report {
	report := gate.Report{Passed: mode != "selection failed", Affected: []string{"./task"}, Commands: []gate.CommandResult{{Argv: []string{"select"}, Stdout: []byte("./task\n")}, {Argv: []string{"check", "./task"}}}}
	if mode == "empty" {
		report.Affected = []string{}
		report.Commands[0].Stdout = nil
		report.Commands[1] = gate.CommandResult{Argv: []string{"check", "{affected}"}, Skipped: "no affected packages"}
	}
	if mode == "selection failed" {
		report.Commands = report.Commands[:1]
		report.Commands[0].ExitCode = 1
		report.Commands[0].Stderr = []byte("affected selection failed")
	}
	return report
}

func checkAffectedAndProgress(t *testing.T, mode string) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"theora.gate.json": `{"affected":["select"],"commands":[["check","{affected}"]]}`})
	f.moveMain(f.base)
	g := &affectedGate{f: f, report: affectedReport(mode)}
	f.e.deps.Limits.MaxAttempts, f.e.deps.Limits.MaxFixRounds = 1, 1
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.moveMain(f.commit(map[string]string{"external.txt": "head moved\n"}))
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.e.deps.Gate = g
	if g.report.Passed {
		f.done()
	} else {
		f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	}
	if g.calls != 1 {
		t.Fatal("gate did not execute exactly once", g.calls)
	}
	rows := runsAt(f.runs("t1"), "gate")
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	checkGateRecord(t, f, rows[0], g.report)
	if !g.report.Passed && (rows[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 0) {
		t.Fatal("failed selection reached review", rows[0])
	}
}

func checkGateRecord(t *testing.T, f *fixture, run store.Run, want gate.Report) {
	var got struct {
		Passed   bool
		Affected []string
		Commands []struct {
			Argv    []string
			Exit    int `json:"exit_code"`
			Skipped string
		}
	}
	if err := json.Unmarshal([]byte(run.Result), &got); err != nil {
		t.Fatal(err)
	}
	if got.Passed != want.Passed || !reflect.DeepEqual(got.Affected, want.Affected) || len(got.Commands) != len(want.Commands) {
		t.Fatalf("stored=%+v want=%+v", got, want)
	}
	for i, command := range got.Commands {
		if !reflect.DeepEqual(command.Argv, want.Commands[i].Argv) || command.Exit != want.Commands[i].ExitCode || command.Skipped != want.Commands[i].Skipped {
			t.Fatal("incorrect command summary", command)
		}
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var results []gate.CommandResult
	for _, event := range events {
		if event.Kind == "tool_result" {
			var command gate.CommandResult
			if err := json.Unmarshal([]byte(event.Payload), &command); err != nil {
				t.Fatal(err)
			}
			results = append(results, command)
		}
	}
	if !reflect.DeepEqual(results, want.Commands) {
		t.Fatalf("raw results=%+v want=%+v", results, want.Commands)
	}
}

func TestGateTaskChecks(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"pass", "check_failure", "gate_failure", "absent", "merged"} {
		t.Run(mode, func(t *testing.T) { checkTaskChecks(t, mode) })
	}
	for _, mode := range []string{"same", "argv", "file", "base", "reason", "order"} {
		t.Run("unchanged_"+mode, func(t *testing.T) { checkUnchangedChecks(t, mode) })
	}
	t.Run("packages", checkTaskCheckPackages)
}

func checkTaskChecks(t *testing.T, mode string) {
	t.Parallel()
	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass"), gateArgs("pass")}
	if mode == "check_failure" {
		tasks[0].Checks[0] = gateArgs("fail")
	}
	f := newFixture(t, tasks, nil)
	f.e.deps.Limits.MaxAttempts, f.e.deps.Limits.MaxFixRounds = 1, 1
	if mode == "gate_failure" {
		f.setGate(gateArgs("fail"))
	}
	if mode == "absent" {
		if err := os.Remove(filepath.Join(f.dir, "theora.gate.json")); err != nil {
			t.Fatal(err)
		}
		f.base = f.commit(nil)
		f.moveMain(f.base)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Task checks:", `["fixture","pass"]`)
		if mode == "absent" {
			requireText(t, requestText(req), "(gate 없음: 실행하지 않음)")
		}
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			requireText(t, req.Items[len(req.Items)-1].Output, "gate passed", "showing 1-2")
			return passReview(), nil
		}
		requireText(t, requestText(req), "Task checks:")
		if mode == "absent" {
			requireText(t, requestText(req), "(gate 없음: 실행하지 않음)")
			return passReview(), nil
		}
		rows := runsAt(f.runs("t1"), "gate")
		requireText(t, requestText(req), fmt.Sprintf(`read_output "gate-%d-3"`, rows[0].ID))
		if mode == "merged" {
			f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
		}
		return response(toolCall("read_output", map[string]any{"call_id": fmt.Sprintf("gate-%d-2", rows[0].ID)})), nil
	})
	failed := mode == "check_failure" || mode == "gate_failure"
	if failed {
		f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	} else {
		f.done()
	}
	if failed && (runsAt(f.runs("t1"), "gate")[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 0) {
		t.Fatal("failed task check reached reviewer")
	}
	checkTaskCheckRuns(t, f, mode)
}

func checkTaskCheckRuns(t *testing.T, f *fixture, mode string) {
	rows := runsAt(f.runs("t1"), "gate")
	if mode == "absent" {
		if len(rows) != 0 {
			t.Fatal("checks ran without a gate", rows)
		}
		return
	}
	commands := append([][]string{gateArgs("pass")}, f.task("t1").Checks...)
	if mode == "gate_failure" {
		commands = [][]string{gateArgs("fail")}
	}
	wantRuns := 1
	if mode == "merged" {
		wantRuns = 2
	}
	if len(rows) != wantRuns {
		t.Fatal("gate runs", rows)
	}
	for i, run := range rows {
		var result struct {
			ChecksKey string `json:"checks_key"`
		}
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			commands = [][]string{gateArgs("pass")}
			if result.ChecksKey != "" || !integrationGate(run) {
				t.Fatal("task checks leaked into merged gate", run)
			}
		} else if len(result.ChecksKey) != 64 {
			t.Fatal("missing checks key", run)
		}
		want, err := (scriptGate{}).Run(f.ctx, f.dir, commands, gate.Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkGateRecord(t, f, run, want)
	}
}

func checkUnchangedChecks(t *testing.T, mode string) {
	t.Parallel()
	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass")}
	f := newFixture(t, tasks, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	a.submit.Adjacent = []agent.Adjacent{{File: "a.go", Rule: "2a", Reason: "cause"}, {File: "b.go", Rule: "2a", Reason: "cause"}}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	previous := a.candidate
	changeTaskCheckInput(f, a, mode)
	a.round, a.entry, a.fromReview = 2, "capture", true
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	want := 1
	if mode == "argv" || mode == "file" || mode == "base" {
		want = 2
	}
	rows := runsAt(f.runs("t1"), "gate")
	if len(rows) != want {
		t.Fatalf("gate runs=%d want=%d: %+v", len(rows), want, rows)
	}
	if a.candidate != previous {
		t.Fatal("test unexpectedly changed candidate")
	}
	if want == 2 && rows[0].CandidateCommit != rows[1].CandidateCommit {
		t.Fatal("checks were not rerun on the same candidate")
	}
}

func changeTaskCheckInput(f *fixture, a *attemptState, mode string) {
	switch mode {
	case "argv":
		a.task.Checks = append(a.task.Checks, gateArgs("pass"))
	case "file":
		a.submit.Adjacent[0].File = "c.go"
	case "base":
		a.base = f.commit(map[string]string{"external.txt": "new base\n"})
		f.moveMain(a.base)
	case "reason":
		a.submit.Adjacent[0].Reason = "clearer cause"
	case "order":
		a.submit.Adjacent[0], a.submit.Adjacent[1] = a.submit.Adjacent[1], a.submit.Adjacent[0]
	}
}
