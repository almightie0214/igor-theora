package taskloop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// checkCommandLifetimes drives one implementer through the command lifetimes
// a Task sees: a timeout kills the command's descendants, shell_stop ends only
// its own job, go build and git commit work with the Task's state and empty
// cache, and the worker's Close at Task end takes background jobs and MCP
// helpers with it.
func checkCommandLifetimes(t *testing.T, exe, fixtureExe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	token := func(name string) string { return name + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) }
	c := &commandLifetimes{tokens: map[string]string{"timeout": token("timeout"), "keep": token("keep"), "drop": token("drop"), "mcp": token("mcp")}, pids: map[string][]uint32{}}
	dir, err := config.SecretsDir(o.Profile)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"servers": map[string]config.MCPServer{"spare": {Command: []string{fixtureExe}, Env: map[string]string{"MCP_TOKEN": c.tokens["mcp"]}}}})
	put(t, filepath.Join(dir, "mcp.json"), string(data))
	stages := []func(codex.Request) (codex.Response, error){c.startCommands, c.checkFinishedCommands, c.checkBackgroundPIDs, c.checkStoppedJob, c.checkUnrelatedJob}
	phase := 0
	impl := &script{answer: func(_ context.Context, r codex.Request) (codex.Response, error) {
		err := fmt.Errorf("unexpected request in phase %d", phase)
		if phase < len(stages) {
			var res codex.Response
			if res, err = stages[phase](r); err == nil {
				phase++
				return res, nil
			}
		}
		t.Error(err)
		return codex.Response{}, err
	}}
	o.Orchestrator, o.Implementer = &script{turns: []codex.Response{reply(spawn("commands"), call("wait"))}}, impl
	var progress bytes.Buffer
	o.Progress = &progress
	if res, err := run(t.Context(), g.ID, o); err == nil || res.Reason != "all_blocked" || phase != 5 {
		t.Fatalf("%+v %v, phase %d\n%s", res, err, phase, progress.String())
	}
	for _, id := range []string{"keep", "mcp"} {
		if err := c.gone(id); err != nil {
			t.Error(err)
		}
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}

// commandLifetimes is what the command-lifetime stages share: each command's
// token, the PIDs it printed and the ids of the two background jobs.
type commandLifetimes struct {
	tokens     map[string]string
	pids       map[string][]uint32
	keep, drop string
}

// Each command starts a grandchild under the same token and prints both PIDs.
func (c *commandLifetimes) tree(id string) string {
	return `node -e "const c=require('child_process').spawn(process.execPath,['-e','setInterval(()=>{},1000)',process.argv[1]],{stdio:'ignore'});console.log(process.pid,c.pid);setInterval(()=>{},1000)" ` + c.tokens[id]
}

func (c *commandLifetimes) parse(id, out string) error {
	m := regexp.MustCompile(`(\d+) (\d+)`).FindStringSubmatch(out)
	if m == nil {
		return fmt.Errorf("%s printed no PIDs: %q", id, out)
	}
	for _, s := range m[1:] {
		n, _ := strconv.ParseUint(s, 10, 32)
		c.pids[id] = append(c.pids[id], uint32(n))
	}
	return nil
}

func (c *commandLifetimes) gone(id string) error {
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(25 * time.Millisecond) {
		if left, err := running(c.pids[id], c.tokens[id]); err != nil || !left {
			return err
		}
	}
	return fmt.Errorf("%s left processes %v", id, c.pids[id])
}

func lifetimeCall(id, name string, args map[string]any) codex.Item {
	data, _ := json.Marshal(args)
	return codex.Item{Kind: "function_call", CallID: id, Name: name, Arguments: string(data)}
}

// startCommands starts two background jobs, a command that times out, a Go
// build, a git commit and an MCP helper's child.
func (c *commandLifetimes) startCommands(codex.Request) (codex.Response, error) {
	return reply(
		lifetimeCall("mod", "write", map[string]any{"path": "go.mod", "content": "module example.test/probe\n\ngo 1.22\n"}),
		lifetimeCall("main", "write", map[string]any{"path": "main.go", "content": "package main\n\nfunc main() {}\n"}),
		shellCall("keep", c.tree("keep"), true),
		shellCall("drop", c.tree("drop"), true),
		lifetimeCall("timeout", "shell", map[string]any{"command": c.tree("timeout"), "timeout_seconds": 2}),
		lifetimeCall("build", "shell", map[string]any{"command": shellLine("echo %USERPROFILE%&& go env GOCACHE && go build -o probe-bin .", "echo $HOME && go env GOCACHE && go build -o probe-bin ."), "env": map[string]string{"GOTELEMETRY": "off", "GOPROXY": "off"}}),
		lifetimeCall("git", "shell", map[string]any{"command": "git init -q probe && git -C probe -c user.name=Fixture -c user.email=test@localhost commit -q --allow-empty -m probe && git -C probe log --format=%s"}),
		lifetimeCall("child", "mcp__spare__child", map[string]any{}),
	), nil
}

// checkFinishedCommands finds the timed-out command's tree gone, the build
// and commit done, and the MCP child's PIDs, then asks for the background
// jobs' PIDs.
func (c *commandLifetimes) checkFinishedCommands(r codex.Request) (codex.Response, error) {
	var err error
	c.keep, c.drop = strings.TrimPrefix(callOutput(r, "keep"), "id="), strings.TrimPrefix(callOutput(r, "drop"), "id=")
	out := callOutput(r, "timeout")
	if !strings.Contains(out, "stopped=timeout") {
		err = fmt.Errorf("timeout: %q", out)
	} else if err = c.parse("timeout", out); err == nil {
		err = c.gone("timeout")
	}
	if err == nil {
		err = checkBuildOutput(callOutput(r, "build"))
	}
	if out := callOutput(r, "git"); err == nil && !strings.HasPrefix(out, "exit_code=0\nstdout:\nprobe") {
		err = fmt.Errorf("git: %q", out)
	}
	if err == nil {
		err = c.parse("mcp", callOutput(r, "child"))
	}
	if err != nil {
		return codex.Response{}, err
	}
	return reply(lifetimeCall("keep-pids", "shell_output", map[string]any{"id": json.Number(c.keep)}), lifetimeCall("drop-pids", "shell_output", map[string]any{"id": json.Number(c.drop)})), nil
}

// checkBackgroundPIDs records both background jobs' PIDs and stops one.
func (c *commandLifetimes) checkBackgroundPIDs(r codex.Request) (codex.Response, error) {
	err := c.parse("keep", callOutput(r, "keep-pids"))
	if err == nil {
		err = c.parse("drop", callOutput(r, "drop-pids"))
	}
	if err != nil {
		return codex.Response{}, err
	}
	return reply(lifetimeCall("stop", "shell_stop", map[string]any{"id": json.Number(c.drop)})), nil
}

// checkStoppedJob finds the stopped job's tree gone.
func (c *commandLifetimes) checkStoppedJob(r codex.Request) (codex.Response, error) {
	if out := callOutput(r, "stop"); strings.HasPrefix(out, "error:") {
		return codex.Response{}, fmt.Errorf("stop: %q", out)
	}
	if err := c.gone("drop"); err != nil {
		return codex.Response{}, err
	}
	return reply(lifetimeCall("keep-after", "shell_output", map[string]any{"id": json.Number(c.keep)}), lifetimeCall("alive", "shell", map[string]any{"command": "echo alive"})), nil
}

// checkUnrelatedJob finds the other job and the worker still running after
// the stop.
func (c *commandLifetimes) checkUnrelatedJob(r codex.Request) (codex.Response, error) {
	left, e := running(c.pids["keep"], c.tokens["keep"])
	if out := callOutput(r, "keep-after"); e != nil || !left || !strings.HasPrefix(out, "running") {
		return codex.Response{}, fmt.Errorf("unrelated job after stop: %q, left %t, %v", out, left, e)
	}
	if out := callOutput(r, "alive"); !strings.HasPrefix(out, "exit_code=0\nstdout:\nalive") {
		return codex.Response{}, fmt.Errorf("worker after stop: %q", out)
	}
	return reply(report("done", "commands checked")), nil
}

// The build ran on the Task's own cache next to its state folder.
func checkBuildOutput(out string) error {
	lines := strings.Fields(strings.TrimPrefix(out, "exit_code=0\nstdout:\n"))
	if !strings.HasPrefix(out, "exit_code=0") || len(lines) < 2 || !strings.HasPrefix(lines[1], filepath.Join(filepath.Dir(lines[0]), "cache")) {
		return fmt.Errorf("build: %q", out)
	}
	return nil
}

// With a short no_progress_minutes, a command that only waits and one that
// only computes are both stopped, and the model and the decisions say why.
func checkStall(t *testing.T, exe string) {
	t.Helper()
	g, o, _ := fixture(t, testdir.New(t))
	o.WorkerExe, o.StartWorker = exe, nil
	put(t, filepath.Join(o.Home, "config", "theora.json"), strings.Replace(roleSettings, `"no_progress_minutes":3`, `"no_progress_minutes":0.03`, 1))
	wait := shellLine(`node -e "setTimeout(()=>{},30000)"`, "sleep 30")
	busy := shellLine(`node -e "for(;;){}"`, "while :; do :; done")
	impl := &script{answer: func(_ context.Context, r codex.Request) (codex.Response, error) {
		if callOutput(r, "wait") == "" {
			return reply(shellCall("wait", wait, false), shellCall("busy", busy, false)), nil
		}
		for _, id := range []string{"wait", "busy"} {
			if out := callOutput(r, id); !strings.Contains(out, "stopped=stalled") {
				return codex.Response{}, fmt.Errorf("%s: %q", id, out)
			}
		}
		return reply(report("done", "both stopped")), nil
	}}
	// The orchestrator has nothing to say after the wait, so the Task stops there.
	o.Orchestrator, o.Implementer = &script{turns: []codex.Response{reply(spawn("stall"), call("wait"))}}, impl
	var progress bytes.Buffer
	o.Progress = &progress
	if res, err := run(t.Context(), g.ID, o); err == nil || res.Reason != "all_blocked" || len(impl.requests) != 2 {
		t.Fatalf("%+v %v, requests %d", res, err, len(impl.requests))
	}
	var stopped int
	if err := taskDB(t).QueryRow("select count(*) from decisions where actor='harness' and reason like '%1.8s 동안 출력과 입출력이 늘지 않음'").Scan(&stopped); err != nil || stopped != 2 {
		t.Fatalf("stall decisions %d, %v", stopped, err)
	}
	if !strings.Contains(progress.String(), "harness: 명령을 멈춤: "+wait) || !strings.Contains(progress.String(), "1.8s 동안") {
		t.Fatalf("progress: %s", progress.String())
	}
	checkWorkspaceRemoved(t, progress.String(), o.Home)
}
