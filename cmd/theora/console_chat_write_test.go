package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

// The provider, judge and repository are fake; no process execution is requested.
func checkConsoleChatWrite(t *testing.T, s *store.Store, h http.Handler, project string, chat int64, folder string) {
	settings := settingsFileIn("theora.json")
	cfg, err := config.ParseWith(settings, []byte("{}"), []byte(readFileString(t, settings)))
	designOK(t, err)
	roles := filepath.Join(project, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "AGENTS.md"), "Common harness instructions.")
	designOK(t, os.MkdirAll(filepath.Join(roles, "designer"), 0700))
	designOK(t, os.WriteFile(filepath.Join(roles, "designer", "agent.md"), []byte(strings.Repeat("Work within the chat scope. Finish with reply. ", 100)), 0600))
	designOK(t, os.WriteFile(filepath.Join(roles, "designer", "tools.md"), []byte("Use write_file for edits and reply to finish."), 0600))
	path := filepath.Join(folder, "from-chat.txt")
	outside := filepath.Join(project, "outside-chat.txt")
	provider := &chatWriteProvider{path: path, folder: folder, outside: outside}
	judge := &chatWriteJudge{}
	role := engine.Role{Provider: "codex", Model: "test", ContextTokens: 200000}
	parent := contractContext(t)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	waiting := make(chan chan struct{})
	e := engine.New(engine.Deps{Store: s, ProjectPath: project, Branch: "main", RoleContractsDir: roles, HarnessContract: filepath.Join(roles, "AGENTS.md"), Git: chatWriteGit{dir: project}, Provider: provider, Judge: judge, Clock: chatWriteApprovalClock{chatWriteClock{at: time.Now()}, waiting}, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role}, Revision: func() string { return "" }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AfterTick: func() {
		_, turns, err := s.DesignChat(parent, chat)
		if err == nil && len(turns) > 0 && turns[0].Complete() {
			cancel()
		}
	}})
	done := make(chan struct{})
	var runErr error
	go func() {
		runErr = e.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	select {
	case release := <-waiting:
		checkConsoleChatWriteApproval(t, h, chat, outside)
		close(release)
	case <-done:
		t.Fatalf("engine finished without requesting approval: %v", runErr)
	case <-parent.Done():
		t.Fatal("engine did not request approval", parent.Err())
	}
	<-done
	if !errors.Is(runErr, context.Canceled) {
		t.Fatalf("engine run: %v; calls=%d", runErr, provider.calls)
	}
	_, turns, err := s.DesignChat(parent, chat)
	designOK(t, err)
	if len(turns) != 1 || turns[0].Answer != "wrote" || provider.results["write"] != "ok" || !strings.Contains(provider.results["outside"], "tool_denied: 사용자가 거부했다") {
		t.Fatalf("turns=%+v calls=%d results=%v", turns, provider.calls, provider.results)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatal("sandbox wrote outside its chat range", err)
	}
	if len(judge.texts) != 1 || !strings.Contains(judge.texts[0], "outside-chat.txt") {
		t.Fatal("chat policy sent the wrong action to review", judge.texts)
	}
	if string(mcpBytes(t, path)) != "sandbox write" {
		t.Fatal("write_file did not write the chat folder")
	}
}

func checkConsoleChatWriteApproval(t *testing.T, h http.Handler, chat int64, outside string) {
	t.Helper()
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
	turn := detail["turns"].([]any)[0].(map[string]any)
	asks := turn["asks"].([]any)
	if len(asks) != 1 {
		t.Fatalf("want one approval request: %v", turn)
	}
	ask := asks[0].(map[string]any)
	request := ask["request"].(map[string]any)
	_, hasRule := request["rule"]
	if ask["status"] != "pending" || request["path"] != outside || hasRule {
		t.Fatalf("unexpected flagged approval: %v", ask)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatal("action executed before approval", err)
	}
	chatPost(t, h, "/design/decide", consoleRow{"run": ask["run"], "seq": request["seq"], "decision": "deny"}, 200)
}

type chatWriteApprovalClock struct {
	chatWriteClock
	waiting chan chan struct{}
}

func (c chatWriteApprovalClock) Wait(ctx context.Context, d time.Duration) error {
	if d != time.Second {
		return c.chatWriteClock.Wait(ctx, d)
	}
	release := make(chan struct{})
	select {
	case c.waiting <- release:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type chatWriteProvider struct {
	path, folder, outside string
	results               map[string]string
	calls                 int
}

func (p *chatWriteProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	p.calls++
	if p.calls == 1 {
		if len(req.Items) == 0 || !strings.Contains(req.Items[0].Text, "모드: sandbox") || !strings.Contains(req.Items[0].Text, "지정 폴더: "+p.folder) {
			return codex.Response{}, fmt.Errorf("chat scope missing from consumed request: %+v", req.Items)
		}
		args, err := json.Marshal(map[string]string{"path": p.path, "content": "sandbox write"})
		if err != nil {
			return codex.Response{}, err
		}
		outside, err := json.Marshal(map[string]string{"path": p.outside, "content": "must not write"})
		if err != nil {
			return codex.Response{}, err
		}
		return codex.Response{Status: "completed", Provider: req.Provider, Model: req.Model, Items: []codex.Item{{Kind: "function_call", Name: "write_file", CallID: "write", Arguments: string(args)}, {Kind: "function_call", Name: "write_file", CallID: "outside", Arguments: string(outside)}}}, nil
	}
	p.results = map[string]string{}
	for _, item := range req.Items {
		if item.Kind == "function_call_output" {
			p.results[item.CallID] = item.Output
		}
	}
	if p.results["write"] != "ok" || !strings.Contains(p.results["outside"], "tool_denied: 사용자가 거부했다") {
		return codex.Response{}, fmt.Errorf("write_file results: %v", p.results)
	}
	return codex.Response{Status: "completed", Provider: req.Provider, Model: req.Model, Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "reply", Arguments: `{"text":"wrote"}`}}}, nil
}

type chatWriteGit struct {
	engine.Git
	dir string
}

func (g chatWriteGit) Upstream(context.Context, string) (string, bool, error) {
	return "origin", true, nil
}
func (g chatWriteGit) RemoteHead(context.Context, string, string) (string, error) { return "base", nil }
func (g chatWriteGit) Fetch(context.Context, string, string) (gitops.CommandResult, error) {
	return gitops.CommandResult{}, nil
}
func (g chatWriteGit) BranchHead(context.Context, string) (string, bool, error) {
	return "base", true, nil
}
func (g chatWriteGit) IsAncestor(context.Context, string, string) (bool, error) { return true, nil }
func (g chatWriteGit) PrepareIntegration(context.Context) (string, error)       { return g.dir, nil }
func (g chatWriteGit) WorktreeHead(context.Context, string) (string, error)     { return "base", nil }
func (g chatWriteGit) Local(context.Context, string, ...string) (string, error) { return "", nil }
func (g chatWriteGit) WikiHistory(context.Context, string) (map[string]bool, string, error) {
	return map[string]bool{}, "", nil
}

type chatWriteClock struct{ at time.Time }

func (c chatWriteClock) Now() time.Time { return c.at }
func (c chatWriteClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}
func (c chatWriteClock) Wait(ctx context.Context, _ time.Duration) error {
	<-ctx.Done()
	return ctx.Err()
}

type chatWriteJudge struct{ texts []string }

func (j *chatWriteJudge) Nouls(_ context.Context, text string, questions []codex.JudgeQuestion) (map[string]float64, []codex.RequestUsage, error) {
	if len(questions) != 1 || questions[0].ID != "destructive" {
		return nil, nil, fmt.Errorf("unexpected action questions: %+v", questions)
	}
	j.texts = append(j.texts, text)
	return map[string]float64{"destructive": 1}, []codex.RequestUsage{{Model: "test"}}, nil
}
