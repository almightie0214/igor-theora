package main_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (a *fixtureAgent) taskShell() {
	insist(strings.Contains(a.instructions, "theora MCP의 shell"), "missing shell instruction")
	call := a.codexHost
	if a.cli != "codex" {
		call = func(tool string, args wire) string {
			a.requestPermission(wire{"kind": "other", "title": "theora/" + tool, "toolCallId": "host-" + tool, "rawInput": args}, "yes")
			return a.invoke(tool, args)
		}
	}
	start := call("shell", wire{"command": "echo task-shell-ok", "background": true})
	var id int
	_, err := fmt.Sscanf(start, "id=%d", &id)
	mustFixture(err)
	out := call("shell_output", wire{"id": id})
	insist(strings.Contains(out, "task-shell-ok"), out)
	start = call("shell", wire{"command": "sleep 30", "background": true})
	_, err = fmt.Sscanf(start, "id=%d", &id)
	mustFixture(err)
	call("shell_stop", wire{"id": id})
	if _, err := os.Stat("readonly-probe"); err == nil && strings.Contains(a.instructions, "Theora 역할: reviewer") {
		out = call("shell", wire{"command": "echo forbidden > readonly-probe"})
		insist(!strings.Contains(out, "exit_code=0"), out)
		out = call("shell", wire{"command": "cat readonly-probe"})
		insist(strings.Contains(out, "unchanged"), out)
	}
}

func (a *fixtureAgent) codexTask() {
	a.codexApproval("commandExecution", "native", "decline", wire{"command": "echo native"})
	switch {
	case strings.Contains(a.instructions, "Theora 역할: orchestrator"):
		a.tools("spawn", "propose_done")
		out := a.codexHost("spawn", wire{"description": "write edition", "wait": true})
		insist(strings.Contains(out, "edition complete"), out)
		a.codexHost("propose_done", wire{"reason": "edition ready"})
	case strings.Contains(a.instructions, "Theora 역할: implementer"):
		a.tools("ask", "report")
		a.codexApproval("commandExecution", "look", "accept", wire{"command": "pwd"})
		a.codexApproval("commandExecution", "look-env", "decline", wire{"command": "pwd", "env": wire{"PATH": "."}})
		for id, more := range map[string]wire{"look-announced": {"env": wire{"PATH": "."}}, "look-remote": {"environmentId": "remote"}} {
			more["id"], more["type"], more["command"], more["status"] = id, "commandExecution", "pwd", "inProgress"
			a.codexNotify("item/started", wire{"item": more})
			a.codexApproval("commandExecution", id, "decline", wire{"command": "pwd"})
		}
		a.taskShell()
		out := a.codexHost("shell", wire{"command": "echo approved > edition.txt"})
		insist(strings.Contains(out, "exit_code=0"), out)
		a.codexHost("report", wire{"status": "done", "summary": "edition complete"})
	case strings.Contains(a.instructions, "Theora 역할: reviewer"):
		a.tools("report")
		a.taskShell()
		out := a.codexHost("shell", wire{"command": "cat edition.txt"})
		insist(strings.Contains(out, "approved"), out)
		a.codexHost("report", wire{"findings": []wire{}})
	default:
		panic("missing role")
	}
}

func TestCodexCLITask(t *testing.T) {
	t.Setenv("PATH", agentPath(t))
	cliShellTask(t, true, false)
}

func TestSRTCLITaskShell(t *testing.T) {
	testdir.SRT(t)
	t.Setenv("PATH", agentPath(t))
	for _, codex := range []bool{true, false} {
		cliShellTask(t, codex, true)
	}
}

func cliShellTask(t *testing.T, codex, srt bool) {
	t.Helper()
	home, profile := testdir.Home(t)
	var repo string
	if srt {
		repo = filepath.Join(testdir.New(t), "project")
		if err := testdir.Seed(repo, map[string]string{"readonly-probe": "unchanged", "theora.gate.json": `{"checks":[{"run":"echo ready"}]}`}); err != nil {
			t.Fatal(err)
		}
	} else {
		repo = projectRepo(t)
	}
	if codex {
		cmd := childCLI(t, home, profile, "", "login", codexID)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("login: %s %v", out, err)
		}
		role := []config.Target{asCodex("astra")}
		writeSettings(t, home, config.Roles{Orchestrator: role, Implementer: role, Reviewer: role})
	} else {
		entry := agentConfig(t, "land")
		testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), wire{"roles": allRoles(modelTarget(entry.ID, "chat")), "custom_providers": []config.CustomProvider{entry}})
	}
	id := registerTask(t, home, profile, repo, "write edition.txt", "edition is approved")
	opts := taskOptions(home, profile)
	if srt {
		opts.StartWorker = nil
	}
	if err := testdir.RunTask(t.Context(), id, testdir.TaskModel(t, testdir.Fixed(testdir.Text("unexpected direct call"))), opts); err != nil {
		t.Fatalf("%v\n%s", err, opts.Progress)
	}
	if b, err := os.ReadFile(filepath.Join(repo, "edition.txt")); err != nil || strings.TrimSpace(string(b)) != "approved" {
		t.Fatalf("landing: %s %v", b, err)
	}
}
