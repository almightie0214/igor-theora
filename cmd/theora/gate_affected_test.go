package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func cliAffectedArgs(mode string, args ...string) []string {
	return append([]string{os.Args[0], "-test.run=^TestGateAffectedCLIProcess$", "--", mode}, args...)
}

func TestGateAffectedCLIProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" {
			continue
		}
		args := os.Args[i+1:]
		if args[0] == "select" {
			data, err := io.ReadAll(os.Stdin)
			if err != nil || os.WriteFile(args[1], data, 0600) != nil {
				os.Exit(9)
			}
			fmt.Print(string(data))
		} else {
			fmt.Println("consumed=" + strings.Join(args[1:], ","))
		}
		os.Exit(0)
	}
}

func cliAffectedFile(t *testing.T, dir, trace string) {
	data, err := json.Marshal(map[string]any{"affected": cliAffectedArgs("select", trace), "commands": [][]string{cliAffectedArgs("args", "{affected}")}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), string(data))
}

func affectedCommit(t *testing.T, dir string) {
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-qm", "fixture change")
}

func TestGateCommandAffectedFromMergeBase(t *testing.T) {
	dir := gitProject(t)
	trace := filepath.Join(t.TempDir(), "input")
	cliAffectedFile(t, dir, trace)
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	for _, name := range []string{"old.txt", "tracked.txt", "staged.txt", "index-only.txt"} {
		writeTestFile(t, filepath.Join(dir, name), "base\n")
	}
	gitTest(t, dir, "add", ".")
	affectedCommit(t, dir)
	gitTest(t, dir, "branch", "-m", "trunk")
	cfgPath := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project.Branch = "trunk"
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "checkout", "-b", "upstream-side")
	writeTestFile(t, filepath.Join(dir, "upstream-only.txt"), "not a task change\n")
	gitTest(t, dir, "add", "upstream-only.txt")
	affectedCommit(t, dir)
	gitTest(t, dir, "remote", "add", "fixture", t.TempDir())
	gitTest(t, dir, "update-ref", "refs/remotes/fixture/trunk", "HEAD")
	gitTest(t, dir, "checkout", "trunk")
	gitTest(t, dir, "branch", "--set-upstream-to=fixture/trunk", "trunk")
	gitTest(t, dir, "mv", "old.txt", "new.txt")
	writeTestFile(t, filepath.Join(dir, "committed.txt"), "committed\n")
	gitTest(t, dir, "add", "committed.txt")
	affectedCommit(t, dir)
	writeTestFile(t, filepath.Join(dir, "index-only.txt"), "index change\n")
	gitTest(t, dir, "add", "index-only.txt")
	writeTestFile(t, filepath.Join(dir, "index-only.txt"), "base\n")
	writeTestFile(t, filepath.Join(dir, "tracked.txt"), "unstaged\n")
	writeTestFile(t, filepath.Join(dir, "staged.txt"), "staged\n")
	gitTest(t, dir, "add", "staged.txt")
	writeTestFile(t, filepath.Join(dir, "untracked.txt"), "untracked\n")
	head := gateGit(t, dir, "rev-parse", "HEAD")
	code, out, stderr := invoke(t, dir, "gate")
	want := "committed.txt\nindex-only.txt\nnew.txt\nold.txt\nstaged.txt\ntracked.txt\nuntracked.txt\n"
	input, err := os.ReadFile(trace)
	if code != 0 || stderr != "" || err != nil || string(input) != want {
		t.Fatalf("code=%d out=%s stderr=%s input=%q err=%v", code, out, stderr, input, err)
	}
	if !strings.Contains(out, "consumed=committed.txt,index-only.txt,new.txt,old.txt,staged.txt,tracked.txt,untracked.txt") || !strings.Contains(out, "테스트 대상 7개 패키지") {
		t.Fatalf("output=%s", out)
	}
	revision := "revision: " + head + " dirty\n"
	if !strings.HasPrefix(out, revision) || !strings.HasSuffix(out, revision) || strings.Count(out, "revision: ") != 2 {
		t.Fatalf("affected gate lacks revision boundaries: %s", out)
	}
}

func TestGateCommandAllFlag(t *testing.T) {
	for _, args := range [][]string{{"gate", "--all"}, {"--all", "gate"}, {"gate", "--all=true"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := t.TempDir() // No Git or config required with --all.
			// Block discovery of a checkout containing the temporary directory.
			if err := os.Mkdir(filepath.Join(dir, "not-repo"), 0700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(dir, ".git"), "gitdir: not-repo\n")
			trace := filepath.Join(t.TempDir(), "must-not-exist")
			cliAffectedFile(t, dir, trace)
			code, out, stderr := invoke(t, dir, args...)
			if code != 0 || stderr != "" || !strings.Contains(out, "consumed=./...") || !strings.Contains(out, "테스트 대상 1개 패키지") {
				t.Fatalf("code=%d out=%s stderr=%s", code, out, stderr)
			}
			if _, err := os.Stat(trace); !os.IsNotExist(err) {
				t.Fatalf("selector ran: %v", err)
			}
			if !strings.HasPrefix(out, "revision: none\n") || !strings.HasSuffix(out, "revision: none\n") || strings.Count(out, "revision: ") != 2 {
				t.Fatalf("all gate lacks revision boundaries: %s", out)
			}
		})
	}
	for _, flag := range []string{"--all", "--all=false"} {
		code, _, stderr := invoke(t, t.TempDir(), "status", flag)
		if code != 2 || !strings.Contains(stderr, "--all is not valid for status") {
			t.Fatalf("%s outside gate: code=%d stderr=%s", flag, code, stderr)
		}
	}
}

func TestGateConsoleAffectedCount(t *testing.T) {
	for _, result := range []string{`{"affected":["./one","./two"]}`, `{"affected":201}`, `{"affected":[]}`} {
		run := store.Run{ID: 1, Stage: "gate", Result: result, Status: "succeeded"}
		want := "테스트 대상 2개 패키지"
		if strings.Contains(result, "201") {
			want = "테스트 대상 201개 패키지"
		}
		if strings.Contains(result, "[]") {
			want = "테스트 대상 0개 패키지"
		}
		row := consoleLogRow(store.TaskLogRun{Run: run}, time.Time{})
		if !strings.Contains(row["header"].(string), want) {
			t.Fatalf("row=%+v", row)
		}
	}
}

func TestGateCommandUnusedAffectedUnchanged(t *testing.T) {
	dir := t.TempDir()
	data, err := json.Marshal(map[string]any{"affected": []string{"absent-selector"}, "commands": [][]string{cliAffectedArgs("args", "plain")}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), string(data))
	code, out, stderr := invoke(t, dir, "gate")
	if code != 0 || stderr != "" || !strings.Contains(out, "consumed=plain") || strings.Contains(out, "테스트 대상") {
		t.Fatalf("code=%d out=%s stderr=%s", code, out, stderr)
	}
}

func TestGateCommandAffectedMissingUpstreamFails(t *testing.T) {
	dir := gitProject(t)
	trace := filepath.Join(t.TempDir(), "must-not-exist")
	cliAffectedFile(t, dir, trace)
	head := gateGit(t, dir, "rev-parse", "HEAD")
	code, out, stderr := invoke(t, dir, "gate")
	if code != 1 || !strings.Contains(stderr, "gate changed paths") {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
	revision := "revision: " + head + " dirty\n"
	if out != revision+revision {
		t.Fatalf("failed affected preparation lacks revision boundaries: %s", out)
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatalf("selector ran: %v", err)
	}
}
