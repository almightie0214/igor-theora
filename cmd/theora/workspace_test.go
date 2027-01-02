package main_test

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func workspaceConsole(t *testing.T, mode string) (*sandboxChat, string) {
	t.Helper()
	home, profile := configuredHome(t)
	calls := make(chatProvider)
	other := func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if testdir.HasMessage(q, "user", "Question") && testdir.ToolOutput(q, "") == "" {
			return testdir.CallReply("ask_human", "questions", []map[string]any{{"question": "Choose", "header": "Choice", "options": []any{}}}), nil
		}
		return testdir.Text("Target reply"), nil
	}
	server := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": calls.chatServe, "other": other}))
	c := &sandboxChat{testConsole: startConsole(t, home, profile, server), home: home, profile: profile, repo: projectRepo(t), provider: calls}
	c.eventsCh = c.events(t.Context(), "")
	c.mode = mode
	if mode == "plan" {
		c.mode = "default"
	}
	c.sandboxOpen()
	target := c.createWithModel(c.repo, "Target", "default", modelTarget("openai", "other"))
	c.waitAttention(c.eventsCh, target, "wait")
	if mode == "plan" {
		c.call("PUT", c.path+"/mode", map[string]any{"planning": true}, 200)
	}
	return c, target
}

func workspaceRun(c *sandboxChat, word string, call codex.Response, mode string, high bool) string {
	c.t.Helper()
	c.sandboxSend(word, call)
	if mode != "plan" && (mode == "default" || high) {
		p := c.sandboxPending()
		if p.Action != "theora" || p.Summary == "" {
			c.t.Fatalf("unreadable workspace card: %+v", p)
		}
		if high && p.Keep != "" {
			c.t.Fatalf("high impact permission can persist: %+v", p)
		}
		if high {
			c.call("POST", c.path+"/asks/"+p.ID, map[string]string{"decision": "conversation"}, 400)
		}
		c.sandboxAnswer(p, "allow_once")
	}
	return c.sandboxResult(word)
}

func TestWorkspaceConversationModes(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"default", "auto", "full", "plan"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c, target := workspaceConsole(t, mode)
			id := strings.TrimPrefix(target, "/api/conversations/")
			workspaceReadChecks(t, c, id)
			sent := workspaceRun(c, "Send elsewhere", testdir.CallReply("conversation_send", "id", id, "text", "Coordination"), mode, false)
			if mode == "plan" {
				if !strings.Contains(sent, "계획 모드") {
					t.Fatal(sent)
				}
			} else {
				c.waitAttention(c.eventsCh, target, "wait")
				if raw := string(c.call("GET", target, nil, 200)); !strings.Contains(raw, "Coordination") {
					t.Fatal(raw)
				}
			}
			result := workspaceRun(c, "Start elsewhere", testdir.CallReply("conversation_start", "project", c.repo, "text", "New coordination"), mode, false)
			if mode == "plan" {
				if !strings.Contains(result, "계획 모드") {
					t.Fatal(result)
				}
			} else {
				var started struct {
					ID, Mode string
					Planning bool
				}
				if json.Unmarshal([]byte(result), &started) != nil || started.ID == "" || started.Mode != "default" {
					t.Fatal(result)
				}
			}
			stopped := workspaceRun(c, "Stop elsewhere", testdir.CallReply("conversation_stop", "id", id), mode, false)
			if mode == "plan" && !strings.Contains(stopped, "계획 모드") {
				t.Fatal(stopped)
			}
			out := workspaceRun(c, "Set full", testdir.CallReply("conversation_set_mode", "id", id, "mode", "full"), mode, true)
			if mode == "plan" {
				if c.view(target).Mode == "full" {
					t.Fatal(out)
				}
			} else if c.view(target).Mode != "full" {
				t.Fatal(out)
			}
		})
	}
}

func TestWorkspacePendingAndArchive(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"default", "auto", "full", "plan"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c, target := workspaceConsole(t, mode)
			id := strings.TrimPrefix(target, "/api/conversations/")
			c.sendMessage(target, "Question")
			waitConsole(t, c.eventsCh, "target question", func() bool { return c.view(target).Pending != nil })
			c.sandboxSend("Do not bypass question", testdir.CallReply("conversation_send", "id", id, "text", "yes"))
			refused := c.sandboxResult("Do not bypass question")
			if mode != "plan" && !strings.Contains(refused, "conversation_reply_pending") {
				t.Fatal(refused)
			}
			answer := map[string]any{"decision": "answer", "answers": map[string][]string{"Choose": {"selected"}}}
			out := workspaceRun(c, "Answer elsewhere", testdir.CallReply("conversation_reply_pending", "id", id, "answer", answer), mode, true)
			if mode == "plan" {
				if !strings.Contains(out, "계획 모드") {
					t.Fatal(out)
				}
				return
			}
			c.waitAttention(c.eventsCh, target, "wait")
			if c.view(target).Pending != nil {
				t.Fatal("target question remains")
			}
			workspaceRun(c, "Archive elsewhere", testdir.CallReply("workspace_archive", "id", id, "action", "archive"), mode, true)
			if raw := string(c.call("GET", "/api/archives", nil, 200)); !strings.Contains(raw, id) {
				t.Fatal(raw)
			}
			c.sandboxSend("Read archive", testdir.CallReply("conversation_read", "id", id))
			c.sandboxResult("Read archive")
			if raw := string(c.call("GET", "/api/archives", nil, 200)); !strings.Contains(raw, id) {
				t.Fatal("read restored archive")
			}
			workspaceRun(c, "Delete archive", testdir.CallReply("workspace_archive", "id", id, "action", "delete"), mode, true)
			c.call("GET", target, nil, 404)
		})
	}
}

func TestWorkspaceStaleCardAndSelfControls(t *testing.T) {
	t.Parallel()
	c, target := workspaceConsole(t, "full")
	id := strings.TrimPrefix(target, "/api/conversations/")
	c.sendMessage(target, "Question")
	waitConsole(t, c.eventsCh, "target question", func() bool { return c.view(target).Pending != nil })
	original := c.view(target).Pending
	answer := map[string]any{"decision": "answer", "answers": map[string][]string{"Choose": {"selected"}}}
	c.sandboxSend("Stale card", testdir.CallReply("conversation_reply_pending", "id", id, "answer", answer))
	pending := c.sandboxPending()
	c.call("POST", target+"/asks/"+original.ID, answer, 200)
	c.waitAttention(c.eventsCh, target, "wait")
	c.sandboxAnswer(pending, "allow_once")
	if out := c.sandboxResult("Stale card"); !strings.Contains(out, "바뀌었습니다") {
		t.Fatal(out)
	}
	own := strings.TrimPrefix(c.path, "/api/conversations/")
	for _, name := range []string{"conversation_send", "conversation_stop", "conversation_reply_pending", "conversation_set_mode", "workspace_archive"} {
		fields := []any{"id", own}
		switch name {
		case "conversation_send":
			fields = append(fields, "text", "self")
		case "conversation_reply_pending":
			fields = append(fields, "answer", answer)
		case "conversation_set_mode":
			fields = append(fields, "mode", "full")
		case "workspace_archive":
			fields = append(fields, "action", "archive")
		}
		c.sandboxSend(name, testdir.CallReply(name, fields...))
		if out := c.sandboxResult(name); !strings.Contains(out, "현재 대화") {
			t.Fatal(out)
		}
	}
}

func TestWorkspaceTaskFinish(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"default", "auto", "full", "plan"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c, _ := workspaceConsole(t, mode)
			testdir.WriteJSON(t, filepath.Join(c.home, "config", "theora.json"), map[string]any{"roles": allRoles(modelTarget("openai", "chat")), "task_defaults": map[string]string{"landing_mode": "review"}})
			for _, action := range []string{"apply", "discard"} {
				job := consoleAddJob(t, c.home, c.profile, projectRepo(t))
				job.finish()
				out := workspaceRun(c, "Finish "+action, testdir.CallReply("task_finish", "id", job.id, "action", action), mode, true)
				var detail struct {
					Summary struct {
						NeedsApproval bool   `json:"needs_approval"`
						Reason        string `json:"end_reason"`
					}
				}
				c.get("/api/tasks/"+job.id, &detail)
				if mode == "plan" {
					if !detail.Summary.NeedsApproval || !strings.Contains(out, "계획 모드") {
						t.Fatal(out, detail)
					}
				} else if detail.Summary.NeedsApproval || detail.Summary.Reason != map[string]string{"apply": "passed", "discard": "discarded"}[action] {
					t.Fatal(out, detail)
				}
			}
		})
	}
}

func TestWorkspaceFullStartAndConversationGrant(t *testing.T) {
	t.Parallel()
	c, target := workspaceConsole(t, "default")
	id := strings.TrimPrefix(target, "/api/conversations/")
	c.sandboxSend("Grant send", testdir.CallReply("conversation_send", "id", id, "text", "First"))
	p := c.sandboxPending()
	if p.Keep != "conversation" {
		t.Fatal(p)
	}
	c.sandboxAnswer(p, "conversation")
	c.sandboxResult("Grant send")
	c.waitAttention(c.eventsCh, target, "wait")
	c.sandboxSend("Granted send", testdir.CallReply("conversation_send", "id", id, "text", "Second"))
	if out := c.sandboxResult("Granted send"); !strings.Contains(out, "true") {
		t.Fatal(out)
	}
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
	workspaceRun(c, "Start full", testdir.CallReply("conversation_start", "project", c.repo, "text", "Full start", "mode", "full"), "auto", true)
	for _, mode := range []string{"auto", "full"} {
		c.call("PUT", c.path+"/mode", map[string]string{"mode": mode}, 200)
		workspaceRun(c, "High impact "+mode, testdir.CallReply("conversation_set_mode", "id", id, "mode", "auto"), mode, true)
	}
}

func TestWorkspaceNativeCardDenial(t *testing.T) {
	t.Parallel()
	c, _ := workspaceConsole(t, "plan")
	for _, kind := range []string{"question", "plan"} {
		call := testdir.CallReply("plan", "title", "Review plan", "body", "Read only")
		if kind == "question" {
			call = testdir.CallReply("ask_human", "questions", []map[string]any{{"question": "Choose", "header": "Choice", "options": []any{}}})
		}
		c.sandboxSend(kind, call)
		p := c.sandboxPending()
		c.sandboxAnswer(p, "deny")
		out := c.sandboxResult(kind)
		if !strings.Contains(out, "거부") || !c.view(c.path).Planning {
			t.Fatal(out)
		}
	}
}

func workspaceReadChecks(t *testing.T, c *sandboxChat, id string) {
	t.Helper()
	for _, name := range []string{"workspace_status", "conversation_read"} {
		call := testdir.CallReply(name)
		if name == "conversation_read" {
			call = testdir.CallReply(name, "id", id)
		}
		c.sandboxSend(name, call)
		if out := c.sandboxResult(name); !strings.Contains(out, id) {
			t.Fatalf("workspace read: %s", out)
		}
	}
}

func TestWorkspaceStaleTaskReview(t *testing.T) {
	t.Parallel()
	c, _ := workspaceConsole(t, "full")
	testdir.WriteJSON(t, filepath.Join(c.home, "config", "theora.json"), map[string]any{"roles": allRoles(modelTarget("openai", "chat")), "task_defaults": map[string]string{"landing_mode": "review"}})
	job := consoleAddJob(t, c.home, c.profile, projectRepo(t))
	job.finish()
	var detail struct{ Review struct{ ID string } }
	c.get("/api/tasks/"+job.id, &detail)
	c.sandboxSend("Old task review", testdir.CallReply("task_finish", "id", job.id, "action", "apply"))
	p := c.sandboxPending()
	c.waitCleanup()
	c.call("POST", "/api/tasks/"+job.id+"/discard", map[string]string{"review_id": detail.Review.ID}, 200)
	c.sandboxAnswer(p, "allow_once")
	if out := c.sandboxResult("Old task review"); !strings.Contains(out, "error:") {
		t.Fatal(out)
	}
}

func TestWorkspaceStopsRunningConversation(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	provider := make(chatProvider)
	asked, stopped := make(chan struct{}, 1), make(chan struct{})
	other := func(r *http.Request, _ codex.Request) (codex.Response, error) {
		asked <- struct{}{}
		<-r.Context().Done()
		close(stopped)
		return codex.Response{}, r.Context().Err()
	}
	c := &sandboxChat{testConsole: startConsole(t, home, profile, testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": provider.chatServe, "other": other}))), home: home, profile: profile, repo: projectRepo(t), provider: provider, mode: "auto"}
	c.eventsCh = c.events(t.Context(), "")
	c.sandboxOpen()
	target := c.createWithModel(c.repo, "Keep working", "default", modelTarget("openai", "other"))
	c.waitAttention(c.eventsCh, target, "work")
	receive(t, asked, c.eventsCh, "the request that is to be stopped") // It works before it asks, and would end without one.
	id := strings.TrimPrefix(target, "/api/conversations/")
	c.sandboxSend("Stop running target", testdir.CallReply("conversation_stop", "id", id))
	if out := c.sandboxResult("Stop running target"); strings.Contains(out, "error:") {
		t.Fatal(out)
	}
	select {
	case <-stopped:
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	if c.view(target).Status == "working" {
		t.Fatal("target is still running")
	}
}
