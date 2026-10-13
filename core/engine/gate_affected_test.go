package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func engineAffectedArgs(mode string, args ...string) []string {
	return append([]string{os.Args[0], "-test.run=^TestEngineAffectedProcess$", "--", mode}, args...)
}

func TestEngineAffectedProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" {
			continue
		}
		args := os.Args[i+1:]
		switch args[0] {
		case "select":
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				os.Exit(9)
			}
			fmt.Print(string(data))
		case "args":
			fmt.Print(strings.Join(args[1:], "\n"))
		case "many":
			for n := 0; n < 201; n++ {
				fmt.Printf("./pkg%d\n", n)
			}
		case "empty":
		case "fail":
			fmt.Println("affected selection failed")
			os.Exit(7)
		}
		os.Exit(0)
	}
}

func TestProcessChildLeavesNoTemplate(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "child")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	result, err := gate.RunCommand(context.Background(), ".", engineAffectedArgs("args", "x"), gate.Options{
		Timeout: waitWindow,
		Env:     map[string]string{"TMP": dir, "TEMP": dir, "TMPDIR": dir},
	})
	if err != nil || result.ExitCode != 0 || string(result.Stdout) != "x" {
		t.Fatalf("child result=%+v error=%v", result, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("child left temporary entries: %v", entries)
	}
}

func setAffectedGate(t *testing.T, f *fixture, mode string) {
	definition := map[string]any{"affected": engineAffectedArgs(mode), "commands": [][]string{engineAffectedArgs("args", "{affected}")}}
	data, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.git.(*fakeGit); ok {
		f.base = f.commit(map[string]string{"theora.gate.json": string(data)})
		f.moveMain(f.base)
		return
	}
	f.write("theora.gate.json", string(data))
	f.gitCmd("add", "theora.gate.json")
	f.gitCmd("commit", "-qm", "Define affected gate")
	f.gitCmd("push", "fixture", "main")
	f.base = f.gitCmd("rev-parse", "HEAD")
}

func TestE2EGateAffectedUsesAttemptBase(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, oneTask(), nil)
	setAffectedGate(t, f, "select")
	head := ""
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "base_commit: "+f.base)
		if n == 0 {
			f.write("during-implement.txt", "advance while attempt is running\n")
			f.commit(nil)
			f.moveMain("HEAD")
		}
		return writeSubmit("t1.txt", "task change\n"), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		f.write("external.txt", "new Goal head\n")
		f.commit(nil)
		f.moveMain("HEAD")
		head = f.head()
		return passReview(), nil
	})
	f.done()
	if head == f.base {
		t.Fatalf("base not distinct: head=%s", head)
	}
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 2 {
		t.Fatalf("gates=%+v", gates)
	}
	for _, run := range gates {
		assertAffectedGateRun(t, f, run)
	}
}

func assertAffectedGateRun(t *testing.T, f *fixture, run store.Run) {
	var result struct {
		Affected []string `json:"affected"`
		Commands []struct {
			Argv []string `json:"argv"`
		} `json:"commands"`
		Passed bool `json:"passed"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Passed || !reflect.DeepEqual(result.Affected, []string{"t1.txt"}) || len(result.Commands) != 2 {
		t.Fatalf("run=%+v result=%+v", run, result)
	}
	if !reflect.DeepEqual(result.Commands[1].Argv, engineAffectedArgs("args", "t1.txt")) {
		t.Fatalf("consumed argv=%v", result.Commands[1].Argv)
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var selected gate.CommandResult
	found := false
	for _, event := range events {
		if event.Kind == "tool_result" && !found {
			if err := json.Unmarshal([]byte(event.Payload), &selected); err != nil {
				t.Fatal(err)
			}
			found = true
		}
	}
	if !found || string(selected.Stdout) != "t1.txt\n" {
		t.Fatalf("actual stdin output=%q events=%+v", selected.Stdout, events)
	}
}

func TestEngineAffectedEmptyAndFailureRecorded(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"empty", "fail"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			setAffectedGate(t, f, mode)
			f.e.deps.Limits.MaxAttempts, f.e.deps.Limits.MaxFixRounds = 1, 1
			if mode == "empty" {
				f.done()
			} else {
				f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			}
			gates := runsAt(f.runs("t1"), "gate")
			if len(gates) == 0 {
				t.Fatal("no gate records")
			}
			if mode == "empty" {
				requireText(t, gates[0].Result, `"affected":[]`, `"skipped":"no affected packages"`, `"passed":true`)
			} else {
				requireText(t, gates[0].Result, "affected selection failed", `"passed":false`)
				if gates[0].Failure != graph.GateFailed || f.provider.count("t1/reviewer") != 0 {
					t.Fatalf("gates=%+v", gates)
				}
			}
		})
	}
}

func TestEngineAffectedLargeListRecorded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	setAffectedGate(t, f, "many")
	f.done()
	gates := runsAt(f.runs("t1"), "gate")
	// A direct fast-forward needs only the candidate gate.
	if len(gates) != 1 {
		t.Fatalf("gates=%+v", gates)
	}
	for _, run := range gates {
		var result struct {
			Affected int `json:"affected"`
			Commands []struct {
				Argv []string `json:"argv"`
			} `json:"commands"`
		}
		if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
			t.Fatal(err)
		}
		if result.Affected != 201 || len(result.Commands) != 2 {
			t.Fatalf("result=%+v", result)
		}
		argv := result.Commands[1].Argv
		if len(argv) != len(engineAffectedArgs("args"))+201 || argv[len(argv)-1] != "./pkg200" {
			t.Fatalf("argv=%v", argv)
		}
	}
}

func TestGateAffectedRecordLimit(t *testing.T) {
	t.Parallel()
	packages := make([]string, 201)
	if got := gateAffectedRecord(packages); got != 201 {
		t.Fatalf("large record=%v", got)
	}
	if got := gateAffectedRecord(packages[:200]); !reflect.DeepEqual(got, packages[:200]) {
		t.Fatalf("bounded list=%v", got)
	}
	if got := gateAffectedRecord(nil); got != nil {
		t.Fatalf("absent record=%v", got)
	}
}
