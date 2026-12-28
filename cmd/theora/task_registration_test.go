package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type taskProject struct {
	t                         *testing.T
	home, profile, repo, path string
	env                       []string
}

func taskSetup(t *testing.T) taskProject {
	t.Helper()
	home, profile := configuredHome(t)
	p := taskProject{t: t, home: home, profile: profile, repo: projectRepo(t), path: filepath.Join(testdir.New(t), "task.json")}
	p.spec("The index is complete", "review")
	return p
}

const indexTitle = "색인 발행"

func (p taskProject) spec(criterion, verify string, design ...string) {
	p.t.Helper()
	c := map[string]string{"text": criterion}
	if verify != "" {
		c["verify"] = verify
	}
	spec := map[string]any{"repo": p.repo, "base": "main", "title": indexTitle, "outcome": "Publish the index", "criteria": []any{c}, "design": design}
	testdir.WriteJSON(p.t, p.path, spec)
}

func (p taskProject) add() string {
	p.t.Helper()
	return addTaskCLI(p.t, p.home, p.profile, p.path, p.env...)
}

func (p taskProject) command(args ...string) (string, error) {
	cmd := childCLI(p.t, p.home, p.profile, "", args...)
	cmd.Env = append(cmd.Env, p.env...)
	b, err := cmd.CombinedOutput()
	return string(b), err
}

func (p taskProject) ok(args ...string) string {
	p.t.Helper()
	out, err := p.command(args...)
	if err != nil {
		p.t.Fatalf("%v: %s (%v)", args, out, err)
	}
	return out
}

func taskAnswers() map[string]testdir.Answer {
	call := testdir.Call
	return map[string]testdir.Answer{
		"planner": testdir.Turns(testdir.Reply(call("spawn", "description", "Write the index"), call("wait"), call("propose_done", "reason", "index ready"))),
		"author":  testdir.Turns(testdir.Reply(call("write", "path", "index.txt", "content", "Contents"), call("report", "status", "done", "summary", "index complete"))),
		"review":  testdir.Fixed(testdir.NoFindings()),
	}
}

// Pause a real run at its first coordinator request so the same Task can be resumed.
func (p taskProject) pause(id string, during func()) {
	p.t.Helper()
	ctx, cancel := context.WithCancel(p.t.Context())
	defer cancel()
	err := p.run(ctx, id, func(*http.Request, codex.Request) (codex.Response, error) {
		if during != nil {
			during()
		}
		cancel()
		return testdir.Text(""), nil
	})
	if !errors.Is(err, context.Canceled) {
		p.t.Fatalf("pause: %v", err)
	}
}

// Behavior 21: registering a specification prints a new Task number and rejects a missing verification method.
func TestTaskRegisterFile(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	p.rejectMissingGate()
	p.rejectLFS()
	id := p.add()
	if !regexp.MustCompile(`^T-[1-9][0-9]*$`).MatchString(id) {
		t.Fatalf("registration number %q", id)
	}
	p.spec("The index has page numbers", "review")
	if another := p.add(); another == id {
		t.Fatalf("registration reused %s", id)
	}
	p.spec("The index has page numbers", "")
	out, err := p.command("task", "add", p.path)
	if err == nil || !strings.Contains(out, "verify") {
		t.Fatalf("missing verification: %s (%v)", out, err)
	}
	// Behavior H2: the registration command locates a malformed specification.
	testdir.Write(t, p.path, "{\n  \"title\": !\n}")
	out, err = p.command("task", "add", p.path)
	if err == nil || !strings.Contains(out, p.path+":2:12:") {
		t.Fatalf("malformed specification: %s (%v)", out, err)
	}
	spec := map[string]any{"repo": p.repo, "base": "main", "outcome": "Publish the index", "criteria": []map[string]string{{"text": "The index is complete", "verify": "review"}}}
	for _, title := range []string{"", " ", "First\nSecond", strings.Repeat("한", 81)} {
		if title != "" {
			spec["title"] = title
		}
		testdir.WriteJSON(t, p.path, spec)
		out, err := p.command("task", "add", p.path)
		if err == nil || !strings.Contains(out, "title") {
			t.Fatalf("title %q: %s (%v)", title, out, err)
		}
	}
}

func TestTaskRegisterOrigin(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	origin := filepath.Join(testdir.New(t), "unreachable.git")
	mustGit(t, p.repo, "remote", "add", "origin", origin)
	if out, err := p.command("task", "add", p.path); err == nil || !strings.Contains(out, "unreachable.git") {
		t.Fatalf("unreachable origin: %s (%v)", out, err)
	}
	mustGit(t, p.repo, "init", "--bare", origin)
	mustGit(t, p.repo, "push", "origin", "main:other")
	other := mustGit(t, p.repo, "rev-parse", "main")
	mustGit(t, p.repo, "commit", "--allow-empty", "-m", "New base")
	base := mustGit(t, p.repo, "rev-parse", "main")
	mustGit(t, p.repo, "branch", "private")
	out := p.ok("task", "add", p.path)
	note := "origin에 main 브랜치가 없어 먼저 push했음 (커밋 " + base[:7] + ")"
	if !strings.Contains(out, note) {
		t.Fatal(out)
	}
	if refs := mustGit(t, origin, "show-ref", "--heads"); refs != base+" refs/heads/main\n"+other+" refs/heads/other" {
		t.Fatal(refs)
	}
	c := startConsole(t, p.home, p.profile, "")
	var tasks []struct{ ID string }
	c.get("/api/tasks", &tasks)
	if len(tasks) != 1 || !strings.Contains(out, tasks[0].ID+" 등록") {
		t.Fatalf("registrations: %+v, output: %s", tasks, out)
	}
	var detail struct {
		Decisions []struct{ Kind, Actor, Choice string }
	}
	c.get("/api/tasks/"+tasks[0].ID, &detail)
	if len(detail.Decisions) != 1 || detail.Decisions[0].Kind != "decision" || detail.Decisions[0].Actor != "harness" || detail.Decisions[0].Choice != note {
		t.Fatal(detail)
	}
}

func (p taskProject) rejectMissingGate() {
	t := p.t
	t.Helper()
	definition := filepath.Join(p.repo, "theora.gate.json")
	contents, err := os.ReadFile(definition)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testdir.Git(p.repo, "rm", "theora.gate.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := testdir.Git(p.repo, "commit", "-m", "Remove the gate definition"); err != nil {
		t.Fatal(err)
	}
	p.spec("The index is complete", "review")
	testdir.Write(t, definition, string(contents))
	out, err := p.command("task", "add", p.path)
	if err == nil || !strings.Contains(out, "theora.gate.json") || !strings.Contains(out, "검사를 직접 돌려 확인하지 않아도 된다") {
		t.Fatalf("missing base definition: %s (%v)", out, err)
	}
	if _, err := testdir.Git(p.repo, "add", "theora.gate.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := testdir.Git(p.repo, "commit", "-m", "Restore the gate definition"); err != nil {
		t.Fatal(err)
	}
}

// rejectLFS refuses a base whose nested attributes hand files to Git LFS.
// A commented-out LFS line stays in the base: the next registration accepts it.
func (p taskProject) rejectLFS() {
	t := p.t
	t.Helper()
	testdir.Write(t, filepath.Join(p.repo, ".gitattributes"), "# *.psd filter=lfs (artwork left LFS)\n")
	testdir.Write(t, filepath.Join(p.repo, "art", ".gitattributes"), "*.psd filter=lfs diff=lfs merge=lfs -text\n")
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "Track artwork with LFS"}} {
		if _, err := testdir.Git(p.repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	out, err := p.command("task", "add", p.path)
	if err == nil || !strings.Contains(out, "Git LFS") || !strings.Contains(out, "(art/.gitattributes)") {
		t.Fatalf("LFS base: %s (%v)", out, err)
	}
	for _, args := range [][]string{{"rm", "-r", "art"}, {"commit", "-m", "Stop tracking artwork with LFS"}} {
		if _, err := testdir.Git(p.repo, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskTitleAcrossConsoleAndStatus(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	if err := p.run(t.Context(), id, testdir.ByModel(taskAnswers())); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, p.home, p.profile, "")
	var list []struct{ ID, Title string }
	var detail struct{ Summary struct{ ID, Title string } }
	var usage struct{ Rows []struct{ Key, Title string } }
	c.get("/api/tasks", &list)
	c.get("/api/tasks/"+id, &detail)
	c.get("/api/usage?by=owner", &usage)
	if len(list) != 1 || list[0].ID != id || list[0].Title != indexTitle || detail.Summary != list[0] ||
		len(usage.Rows) != 1 || usage.Rows[0].Key != id || usage.Rows[0].Title != indexTitle {
		t.Fatalf("titles: list=%v detail=%v usage=%v", list, detail, usage)
	}
	for _, out := range []string{p.ok("status"), p.ok("status", id)} {
		if !strings.Contains(out, indexTitle) {
			t.Fatalf("missing title in status: %s", out)
		}
	}
}

// Behavior 22: starting a conversation about a CLI-registered Task links the conversation to that Task.
func TestTaskLinkedConversation(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) {
		return testdir.Text("Ready to discuss the index."), nil
	})
	c := startConsole(t, p.home, p.profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	c.listChatModels()
	data := c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "project": p.repo, "task": id, "text": "Discuss the index."}, 200)
	var created struct{ ID string }
	if err := json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + created.ID
	var v conversation.View
	c.get(path, &v)
	if v.Task != id {
		t.Fatalf("linked Task %q, want %s", v.Task, id)
	}
	// Archived, the conversation's list entry still names its Task, so the list keeps the two together.
	c.waitReply(events, path, "Ready to discuss the index.")
	cancel()
	c.stop()
	c = startConsole(t, p.home, p.profile, model)
	c.waitCleanup()
	c.call("POST", path+"/archive", nil, 200)
	var listed []struct {
		ID, Task string
		Archived bool
	}
	c.get("/api/conversations", &listed)
	if len(listed) != 1 || listed[0].ID != created.ID || !listed[0].Archived || listed[0].Task != id {
		t.Fatalf("archived conversation in the list: %+v, want Task %s", listed, id)
	}
}

// Behavior 23: revision preserves the Task number and records the changed criterion, and a running Task rejects revision.
func TestTaskReviseSpecification(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	const revised = "The index lists page numbers"
	p.spec(revised, "review")
	p.pause(id, func() {
		out, err := p.command("task", "add", p.path, id)
		if err == nil || !strings.Contains(out, id) || !strings.Contains(out, "도는 중") {
			t.Errorf("revise while running: %s (%v)", out, err)
		}
	})
	if out := p.ok("task", "add", p.path, id); !strings.Contains(out, id) {
		t.Fatalf("revised Task: %s", out)
	}
	status := p.ok("status", id)
	if !strings.Contains(status, "The index is complete") || !strings.Contains(status, revised) {
		t.Fatalf("changed criterion: %s", status)
	}
}

// Behavior 26: a follow-up reaches the coordinator on its next request, and a stopped Task keeps it pending until resumed.
func TestTaskTellCoordinator(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	p.pause(id, nil)
	const queued = "Keep the alphabetical order."
	const live = "Mark appendices with a star."
	p.ok("tell", id, queued)
	if status := p.ok("status", id); !strings.Contains(status, queued) {
		t.Fatalf("pending instruction: %s", status)
	}
	answers := taskAnswers()
	finish := answers["planner"]
	answers["planner"] = testdir.Steps(
		testdir.Check(testdir.CallReply("handoff", "interpretation", "Preparing the index"), func(q codex.Request) {
			if !testdir.ContainsText(q, queued) || testdir.ContainsText(q, live) {
				t.Error("first coordinator request did not receive the queued instruction alone")
			}
			if out, err := p.command("tell", id, live); err != nil {
				t.Errorf("tell: %s (%v)", out, err)
			}
		}),
		func(r *http.Request, q codex.Request) (codex.Response, error) {
			if !testdir.ContainsText(q, queued) || !testdir.ContainsText(q, live) {
				t.Error("next coordinator request did not receive both instructions")
			}
			return finish(r, q)
		},
	)
	if err := p.run(t.Context(), id, testdir.ByModel(answers)); err != nil {
		t.Fatal(err)
	}
}

// Behavior 27: withdrawing removes a pending instruction and refuses one the coordinator already received.
func TestTaskWithdrawInstruction(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	id := p.add()
	c := startConsole(t, p.home, p.profile, "")
	const withdraw = "Remove the appendix."
	const deliver = "Keep the glossary."
	p.ok("tell", id, withdraw)
	p.ok("tell", id, deliver)
	path := "/api/tasks/" + id
	type message struct {
		ID        int64
		Body      string
		Delivered *string `json:"delivered_at"`
	}
	messages := func() []message {
		var d struct{ Messages []message }
		c.get(path, &d)
		return d.Messages
	}
	paths := map[string]string{}
	for _, m := range messages() {
		if m.Delivered == nil {
			paths[m.Body] = fmt.Sprintf("%s/messages/%d", path, m.ID)
		}
	}
	if paths[withdraw] == "" || paths[deliver] == "" {
		t.Fatal("missing pending instructions")
	}
	c.call("DELETE", paths[withdraw], nil, 200)
	for _, m := range messages() {
		if m.Body == withdraw {
			t.Fatal("withdrawn instruction is still listed")
		}
	}
	if err := p.run(t.Context(), id, testdir.ByModel(taskAnswers())); err != nil {
		t.Fatal(err)
	}
	if out := c.call("DELETE", paths[deliver], nil, 400); !bytes.Contains(out, []byte("전해")) {
		t.Fatalf("withdraw delivered instruction: %s", out)
	}
}

// trustedOnlyGlobally makes repo another owner's repository that only the user's
// global Git configuration trusts, leaves the author to that configuration and
// returns the configuration file and the environment for the child process.
func trustedOnlyGlobally(t *testing.T, repo, ident string) (string, []string) {
	t.Helper()
	for _, key := range []string{"user.name", "user.email"} {
		if _, err := testdir.Git(repo, "config", "--unset", key); err != nil {
			t.Fatal(err)
		}
	}
	name, email, _ := strings.Cut(strings.TrimSuffix(ident, ">"), " <")
	config := filepath.Join(testdir.New(t), "gitconfig")
	testdir.Write(t, config, fmt.Sprintf("[user]\n\tname = %s\n\temail = %s\n[safe]\n\tdirectory = %s\n", name, email, filepath.ToSlash(repo)))
	return config, []string{"GIT_CONFIG_GLOBAL=" + config, "GIT_TEST_ASSUME_DIFFERENT_OWNER=1"}
}

// Behavior 102: all four roles receive the complete design saved at registration, and an unreadable design path prevents registration.
// The landing commit of a project trusted only by the user's global Git configuration carries the author that configuration gives.
func TestSRTTaskRegisteredDesign(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	p := taskSetup(t)
	const ident = "Global Author <global@localhost>"
	_, p.env = trustedOnlyGlobally(t, p.repo, ident)
	const design = "Index requirements\n\nEvery chapter appears.\nKeep the page numbers.\n"
	const file = "index-design.md"
	p.spec("The index is complete", "review", file)
	if out, err := p.command("task", "add", p.path); err == nil || !strings.Contains(out, file) || !strings.Contains(out, "open") {
		t.Fatalf("missing design: %s (%v)", out, err)
	}
	testdir.Write(t, filepath.Join(p.repo, file), design)
	id := p.add()
	testdir.Write(t, filepath.Join(p.repo, file), "Superseded after registration.")
	answers := taskAnswers()
	call := testdir.Call
	answers["planner"] = testdir.Turns(testdir.Reply(call("spawn", "description", "Write the index"), call("wait"), call("review", "piece", "p1", "focus", "Check the chapter list"), call("propose_done", "reason", "index ready")))
	var seen sync.Map
	checkDesign := func(role string, answer testdir.Answer) testdir.Answer {
		return func(r *http.Request, q codex.Request) (codex.Response, error) {
			seen.Store(role, true)
			if !testdir.ContainsText(q, design) || testdir.ContainsText(q, "Superseded after registration.") {
				t.Errorf("%s received the wrong design", role)
			}
			return answer(r, q)
		}
	}
	answers["planner"] = checkDesign("coordinator", answers["planner"])
	answers["author"] = checkDesign("implementer", answers["author"])
	review := answers["review"]
	answers["review"] = testdir.Steps(checkDesign("piece reviewer", review), checkDesign("final reviewer", review))
	if err := runTaskCLI(t, p.home, p.profile, id, testdir.ByModel(answers), p.env...); err != nil {
		t.Fatal(err)
	}
	if got, err := testdir.Git(p.repo, "log", "-1", "--format=%an <%ae>|%cn <%ce>", "main"); err != nil || got != ident+"|"+ident {
		t.Fatalf("landing commit identity: %s (%v)", got, err)
	}
	for _, role := range []string{"coordinator", "implementer", "piece reviewer", "final reviewer"} {
		if _, ok := seen.Load(role); !ok {
			t.Errorf("design never reached %s", role)
		}
	}
	// Behavior H6: piece and final review appear as one Task session.
	c := startConsole(t, p.home, p.profile, "", p.env...)
	var detail struct {
		Sessions []struct{ Role, Piece string }
	}
	c.get("/api/tasks/"+id, &detail)
	var reviews []string
	for _, s := range detail.Sessions {
		if s.Role == "reviewer" {
			reviews = append(reviews, s.Piece)
		}
	}
	if !slices.Equal(reviews, []string{""}) {
		t.Fatalf("review sessions by piece: %+v", detail.Sessions)
	}
}
