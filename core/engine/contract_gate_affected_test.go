package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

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
