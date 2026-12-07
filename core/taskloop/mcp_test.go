package taskloop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func configureSRTMCP(t *testing.T, project string, o *options, p *script) {
	t.Helper()
	exe := filepath.Join(o.Home, "bin", "fixture.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", exe, "./core/taskloop/testdata/mcp")
	build.Dir = project
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build MCP: %s, %v", out, err)
	}
	dir, err := config.SecretsDir(o.Profile)
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]any{"servers": map[string]config.MCPServer{
		"local":  {Command: []string{exe}, Env: map[string]string{"MCP_ECHO": "pong"}},
		"broken": {Command: []string{"missing-mcp-fixture.exe"}},
		"early":  {Command: []string{exe, "fail"}},
		"spare":  {Command: []string{exe}},
	}}
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "mcp.json"), string(data))
	const name = "mcp__local__echo"
	o.Implementer = model(func(ctx context.Context, r codex.Request) (codex.Response, error) {
		if toolSpec(r, name) == "" || !strings.Contains(messages(r), "MCP broken:") || !strings.Contains(messages(r), "fixture initialization failed") || !strings.Contains(messages(r), "mcp-early-stderr.log") {
			return codex.Response{}, fmt.Errorf("MCP startup: %s", messages(r))
		}
		text := output(r, name)
		if text == "" {
			return reply(call(name), call("mcp__local__exit")), nil
		}
		failure := output(r, "mcp__local__exit")
		if !strings.Contains(failure, "error: mcp server local exited:") || !strings.Contains(failure, "fixture closing\nfixture cleanup\nfixture stopped") || !strings.Contains(failure, "mcp-local-stderr.log") {
			return codex.Response{}, fmt.Errorf("MCP exit: %q", failure)
		}
		if err := checkMCPOutputFiles(text); err != nil {
			return codex.Response{}, err
		}
		return p.Complete(ctx, r)
	})
}

func checkMCPOutputFiles(text string) error {
	_, after, ok := strings.Cut(text, "[... truncated: 12000 bytes; full output in ")
	path, _, end := strings.Cut(after, " ...]")
	if !ok || !end || len(text) > 8192 || filepath.Base(filepath.Dir(path)) != "shell-output" {
		return fmt.Errorf("unexpected MCP excerpt: %.200s", text)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != strings.Repeat("pong", 3000) {
		return fmt.Errorf("MCP full output %d bytes: %v", len(raw), err)
	}
	raw, err = os.ReadFile(filepath.Join(filepath.Dir(path), "mcp-local-stderr.log"))
	if err != nil || string(raw) != "fixture starting\r\nfixture file only\r\nfixture closing\nfixture cleanup\nfixture stopped" {
		return fmt.Errorf("MCP stderr log: %q, %v", raw, err)
	}
	return nil
}

func checkMCPStderr(t *testing.T, progress string) {
	t.Helper()
	for _, want := range []string{"[mcp local] stderr: ", "mcp-local-stderr.log", "[mcp local] fixture starting\n", "fixture closing\nfixture cleanup\nfixture stopped", "mcp-early-stderr.log", "fixture initialization failed"} {
		if !strings.Contains(progress, want) {
			t.Errorf("progress missing %q: %s", want, progress)
		}
	}
	if strings.Contains(progress, "fixture file only") || strings.Contains(progress, "[mcp local] fixture closing") {
		t.Error("forwarded live stderr after startup")
	}
	db := taskDB(t)
	checkCount := func(query string, want int) {
		t.Helper()
		var got int
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: got %d, want %d, %v", query, got, want, err)
		}
	}
	checkCount("select count(*) from events where summary like '%fixture stopped%' or summary like '%fixture initialization failed%' or summary like '%fixture starting%' or summary like '%fixture file only%'", 0)
	checkCount("select count(*) from events where kind='mcp' and summary like 'MCP local: 연결됨%'", 1)
	checkCount("select count(*) from decisions where choice='MCP local 사용'", 0)
	checkCount("select count(*) from decisions where reason like '%mcp-local-stderr.log%fixture stopped%'", 1)
	checkCount("select count(*) from decisions where reason like '%mcp-early-stderr.log%fixture initialization failed%'", 1)
}

func TestTaskBrokenMCP(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	dir, err := config.SecretsDir(o.Profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "mcp.json"), `{"token":"private-fixture",`)
	var progress bytes.Buffer
	o.Progress = &progress
	p.turns = []codex.Response{reply(write("result.txt", "ok"), report("done", "ready")), reply(report("done", "accepted"))}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v %s", res, err, progress.String())
	}
	requireMCPFailure(t, progress.String(), "invalid mcp.json")
	if strings.Contains(progress.String(), "private-fixture") {
		t.Fatal("decode error contains input")
	}
}

type refusingWorker struct {
	taskloop.Worker
	spawns *atomic.Int32
}

func (w refusingWorker) Spawn([]string, map[string]string, string, func([]byte)) (io.ReadWriteCloser, string, error) {
	w.spawns.Add(1)
	return nil, "", errors.New("spawn refused")
}

func TestTaskDropsFailedMCP(t *testing.T) {
	t.Parallel()
	g, o, _ := fixture(t, testdir.New(t))
	dir, err := config.SecretsDir(o.Profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "mcp.json"), `{"servers":{"stuck":{"command":["stuck.exe"]}}}`)
	var spawns atomic.Int32
	start := o.StartWorker
	o.StartWorker = func(ctx context.Context, exe, dir string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		w, err := start(ctx, exe, dir, policy, env)
		return refusingWorker{w, &spawns}, err
	}
	o.Orchestrator = &script{turns: []codex.Response{reply(spawn("first"), call("wait")), reply(spawn("second"), call("wait")), reply(propose())}}
	o.Implementer = &script{turns: []codex.Response{reply(report("done", "one")), reply(report("done", "two"))}}
	o.Reviewer = &script{turns: []codex.Response{reply(report("done", "pass"))}}
	var progress bytes.Buffer
	o.Progress = &progress
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Reason != "passed" {
		t.Fatalf("%+v %v %s", res, err, progress.String())
	}
	if n := spawns.Load(); n != 1 {
		t.Fatalf("dropped MCP server spawned %d times", n)
	}
	requireMCPFailure(t, progress.String(), "spawn refused")
}

func requireMCPFailure(t *testing.T, progress, reason string) {
	t.Helper()
	if !strings.Contains(progress, reason) {
		t.Fatalf("progress missing %q: %s", reason, progress)
	}
	db := taskDB(t)
	for _, query := range []string{"select count(*) from events where kind='mcp' and instr(summary,?)>0", "select count(*) from decisions where actor='harness' and instr(reason,?)>0"} {
		var count int
		if err := db.QueryRow(query, reason).Scan(&count); err != nil || count != 1 {
			t.Errorf("MCP record: %d, %v (%s)", count, err, query)
		}
	}
}
