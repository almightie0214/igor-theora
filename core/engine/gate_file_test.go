package engine

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGateUsesBaseCommitFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.setGate(childArgs("fail"))
	f.e.deps.Limits.MaxAttempts, f.e.deps.Limits.MaxFixRounds = 1, 1
	// Neither the primary checkout nor the candidate may weaken its own gate.
	f.write("theora.gate.json", gateFile(childArgs("pass")))
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		argv, _ := json.Marshal(childArgs("fail"))
		requireText(t, req.Items[0].Text, "base_commit: "+f.base, "Gate commands:\n- "+string(argv))
		return writeSubmit("theora.gate.json", gateFile(childArgs("pass"))), nil
	})
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	if task := f.task("t1"); task.BlockedReason != string(graph.GateFailed) {
		t.Fatalf("candidate weakened gate: %+v", task)
	}
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 1 || gates[0].Failure != graph.GateFailed {
		t.Fatalf("gate runs: %+v", gates)
	}
	requireText(t, gates[0].Result, "scripted gate failure", `"passed":false`)
	if f.provider.count("t1/reviewer") != 0 || f.gitCmd("rev-parse", "main") != f.base {
		t.Fatal("failed candidate reached review or advanced branch")
	}
}

func TestMergedGateUsesHeadFile(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"fail", "missing", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			f.e.deps.Limits.MaxAttempts = 1
			f.e.deps.Limits.MaxFixRounds = 1
			head := ""
			f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
				switch mode {
				case "fail":
					f.setGate(childArgs("fail"))
				case "missing":
					f.gitCmd("rm", "theora.gate.json")
					f.gitCmd("commit", "-qm", "Remove gate at new head")
				case "invalid":
					f.write("theora.gate.json", `{"commands":[]}`)
					f.gitCmd("add", "theora.gate.json")
					f.gitCmd("commit", "-qm", "Invalid gate at new head")
				}
				f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
				head = f.gitCmd("rev-parse", "refs/heads/goal/g1")
				return passReview(), nil
			})
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			if task := f.task("t1"); task.BlockedReason != string(graph.MergedGateFailed) {
				t.Fatalf("new head gate ignored: %+v", task)
			}
			gates := runsAt(f.runs("t1"), "gate")
			if len(gates) != 2 || gates[0].Status != "succeeded" || gates[1].Failure != graph.MergedGateFailed {
				t.Fatalf("merged gate runs: %+v", gates)
			}
			reason := "scripted gate failure"
			if mode != "fail" {
				reason = "theora.gate.json at " + head
			}
			requireText(t, gates[1].Result, reason, `"passed":false`)
			if f.gitCmd("rev-parse", "main") != head {
				t.Fatal("failed merged gate advanced branch")
			}
		})
	}
}

func TestMergedGateIgnoresCandidateFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	definition := func(mode, timeout string) string {
		return "{\n\"commands\":[\n" + gateFileCommand(childArgs(mode)) + "\n],\n\n\n\n\n\"timeout\":\"" + timeout + "\"\n}\n"
	}
	f.write("theora.gate.json", definition("pass", "30m"))
	f.gitCmd("add", "theora.gate.json")
	f.gitCmd("commit", "-qm", "Separate command and timeout changes")
	f.gitCmd("push", "fixture", "main")
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("theora.gate.json", definition("fail", "30m")), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.write("theora.gate.json", definition("pass", "1m"))
		f.gitCmd("add", "theora.gate.json")
		f.gitCmd("commit", "-qm", "New head timeout")
		f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
		return passReview(), nil
	})
	f.done()
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 2 || gates[0].Status != "succeeded" || gates[1].Status != "succeeded" {
		t.Fatalf("candidate gate used instead of integration-side commits: %+v", gates)
	}
	requireText(t, gates[1].Result, "gate passed", `"passed":true`)
	data, err := f.git.FileAt(f.ctx, f.task("t1").MergedCommit, "theora.gate.json")
	if err != nil || string(data) != definition("fail", "1m") {
		t.Fatalf("merged file must differ from executed head definition: %s, %v", data, err)
	}
}

func TestMissingGateFileFailsGate(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			if mode == "missing" {
				f.gitCmd("rm", "theora.gate.json")
			} else {
				f.write("theora.gate.json", `{"commands":[]}`)
				f.gitCmd("add", "theora.gate.json")
			}
			f.gitCmd("commit", "-qm", "Unusable base gate")
			f.gitCmd("push", "fixture", "main")
			base := f.gitCmd("rev-parse", "HEAD")
			f.e.deps.Limits.MaxAttempts, f.e.deps.Limits.MaxFixRounds = 1, 1
			f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return writeSubmit("theora.gate.json", gateFile(childArgs("pass"))), nil
			})
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			if task := f.task("t1"); task.BlockedReason != string(graph.GateFailed) {
				t.Fatalf("bad gate did not fail in gate stage: %+v", task)
			}
			gates := runsAt(f.runs("t1"), "gate")
			if len(gates) != 1 || gates[0].Failure != graph.GateFailed {
				t.Fatalf("bad gate runs: %+v", gates)
			}
			requireText(t, gates[0].Result, "theora.gate.json at "+base, `"passed":false`)
			if mode == "invalid" {
				requireText(t, gates[0].Result, "gate.commands must contain at least one command")
			}
			if f.provider.count("t1/reviewer") != 0 {
				t.Fatal("bad gate reached review")
			}
		})
	}
}

func TestGateFileTimeout(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.write("theora.gate.json", `{"commands":[`+gateFileCommand(childArgs("tree", "heartbeat"))+`],"timeout":"50ms"}`)
	f.gitCmd("add", "theora.gate.json")
	f.gitCmd("commit", "-qm", "Short gate timeout")
	f.gitCmd("push", "fixture", "main")
	f.e.deps.Limits.MaxAttempts, f.e.deps.Limits.MaxFixRounds = 1, 1
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 1 || gates[0].Failure != graph.GateFailed {
		t.Fatalf("gate file timeout not enforced: %+v", gates)
	}
	requireText(t, gates[0].Result, "context deadline exceeded", `"passed":false`)
}

func gateFileCommand(argv []string) string {
	data, _ := json.Marshal(argv)
	return string(data)
}
