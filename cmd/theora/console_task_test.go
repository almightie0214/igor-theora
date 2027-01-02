package main_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type consoleJob struct {
	t                       *testing.T
	home, profile, repo, id string
	plan, work, afterReport []codex.Item
	onPlan                  func(context.Context) error
}

func consoleAddJob(t *testing.T, home, profile, repo string) *consoleJob {
	t.Helper()
	id := registerTask(t, home, profile, repo, "Publish the edition note", "The note is ready")
	return &consoleJob{t: t, home: home, profile: profile, repo: repo, id: id}
}

func consoleNewJob(t *testing.T) *consoleJob {
	t.Helper()
	home, profile := configuredHome(t)
	return consoleAddJob(t, home, profile, projectRepo(t))
}

func (j *consoleJob) answers() map[string]testdir.Answer {
	plan := append(slices.Clone(j.plan),
		testdir.Call("spawn", "description", "Write the edition note"),
		testdir.Call("wait"),
		testdir.Call("propose_done", "reason", "edition ready"))
	planner := testdir.Turns(testdir.Reply(plan...))
	return map[string]testdir.Answer{
		"planner": func(r *http.Request, q codex.Request) (codex.Response, error) {
			if j.onPlan != nil {
				if err := j.onPlan(r.Context()); err != nil {
					return codex.Response{}, err
				}
			}
			return planner(r, q)
		},
		"author": testdir.Turns(j.workReply()),
		"review": testdir.Fixed(testdir.NoFindings()),
	}
}

func (j *consoleJob) workReply() codex.Response {
	work := append(slices.Clone(j.work),
		testdir.Call("write", "path", "edition.txt", "content", "First edition\n"),
		testdir.Call("report", "status", "done", "summary", "edition ready"))
	return testdir.Reply(append(work, j.afterReport...)...)
}

func (j *consoleJob) answer() testdir.Answer { return testdir.ByModel(j.answers()) }

func (j *consoleJob) finish() {
	j.t.Helper()
	if err := taskRunner(j.t, j.home, j.profile, j.id, j.answer())(j.t.Context()); err != nil {
		j.t.Fatal(err)
	}
}

func (j *consoleJob) session(c *testConsole, role string) string {
	j.t.Helper()
	var d struct {
		Sessions []struct {
			ID   int
			Role string
		}
	}
	c.get("/api/tasks/"+j.id, &d)
	for _, s := range d.Sessions {
		if s.Role == role {
			return fmt.Sprintf("/api/tasks/%s/sessions/%d", j.id, s.ID)
		}
	}
	j.t.Fatalf("no %s session for %s", role, j.id)
	return ""
}

// Behavior 68: the Task list shows which registered Tasks are waiting, running or finished.
func TestConsoleTaskListStates(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"passed", "canceled"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			checkConsoleTaskStates(t, reason)
		})
	}
}

func checkConsoleTaskStates(t *testing.T, reason string) {
	t.Helper()
	j := consoleNewJob(t)
	waiting := consoleAddJob(t, j.home, j.profile, j.repo)
	c := startConsole(t, j.home, j.profile, "")
	c.waitCleanup()
	check := func(id, state string) {
		t.Helper()
		var tasks []store.TaskSummary
		c.get("/api/tasks", &tasks)
		for _, task := range tasks {
			if task.ID == id && task.Display == state {
				return
			}
		}
		t.Fatalf("expected %s to be %s in task list: %+v", id, state, tasks)
	}
	started, release := make(chan struct{}), make(chan struct{})
	markStarted := sync.OnceFunc(func() { close(started) })
	j.onPlan = func(ctx context.Context) error {
		markStarted()
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	run := taskRunner(j.t, j.home, j.profile, j.id, j.answer())
	events := c.events(t.Context(), "")
	ctx, cancel := testdir.IdleContext(t.Context(), events.stream, 30*time.Second, events.activity)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	result := make(chan error, 1)
	wg.Go(func() { result <- run(ctx) })
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("Task ended before planning: %v", err)
	case <-ctx.Done():
		t.Fatalf("Task did not begin planning: %v", context.Cause(ctx))
	}
	check(j.id, "running")
	check(waiting.id, "waiting")
	terminal := c.events(ctx, "")
	if reason == "canceled" {
		c.call("POST", "/api/tasks/"+j.id+"/stop", nil, http.StatusOK)
	} else {
		close(release)
	}
	waitTaskStatus(t, ctx, terminal, j.id, reason)
	check(j.id, "stopped")
	c.call("POST", "/api/tasks/"+j.id+"/stop", nil, http.StatusConflict)
	err := <-result
	if reason == "passed" && err != nil || reason == "canceled" && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected %s, run returned %v", reason, err)
	}
}

func waitTaskStatus(t *testing.T, ctx context.Context, events consoleEvents, task, status string) {
	t.Helper()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %s %s: %v", task, status, ctx.Err())
		case event, ok := <-events.stream:
			if !ok {
				t.Fatalf("stream closed before %s %s", task, status)
			}
			if event.Kind != "task_status" {
				continue
			}
			var row store.Event
			if err := json.Unmarshal([]byte(event.Data), &row); err != nil {
				t.Fatal(err)
			}
			if row.Task == task && row.Summary == status {
				return
			}
		}
	}
}

// Behaviors 69 and F4: the piece transcript shows command outcomes including denied network connections.
func TestSRTTaskNetwork(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	j, network, proxy := networkJob(t)
	c := startConsole(t, j.home, j.profile, "")
	const note = "Edition note\nPreserve the author's spelling."
	slow := "sleep 30"
	if runtime.GOOS == "windows" {
		slow = "ping -n 30 127.0.0.1"
	}
	j.work = []codex.Item{
		{Kind: "message", Role: "assistant", Text: note},
		testdir.Call("report", "status", "not valid", "summary", "Rejected report"),
		testdir.Call("shell", "command", "echo denied", "background", "invalid"),
		testdir.Call("shell", "command", "echo edition-verified"),
		testdir.Call("shell", "command", "exit 7"),
		testdir.Call("shell", "command", "echo nowhere", "dir", "missing-folder"),
		testdir.Call("shell", "command", slow, "timeout_seconds", 1),
		testdir.Call("shell", "command", networkCommand),
	}
	// A call after a terminating report is archived but never receives a result.
	j.afterReport = []codex.Item{testdir.Call("shell", "command", "echo pending")}
	const projectInstructions = "# CLAUDE.md\nCheck the project files."
	var head atomic.Pointer[codex.Request]
	firstRun := make(chan *os.Process, 1)
	answers := j.answers()
	answers["planner"] = testdir.Steps(answers["planner"], testdir.Fixed(testdir.Reply(testdir.Call("wait"), testdir.Call("propose_done", "reason", "edition ready"))))
	networkCall := testdir.Call("shell", "command", networkCommand)
	checkContract := func(q codex.Request) {
		if !testdir.ContainsText(q, projectInstructions) {
			t.Error("missing project instructions")
		}
		head.Store(&q)
	}
	author := answers["author"]
	answers["chat"] = network.scores(t)
	answers["author"] = testdir.Steps(
		testdir.Check(testdir.Reply(networkCall), checkContract),
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			checkContract(q)
			if testdir.ToolOutput(q, networkCall.CallID) == "" {
				t.Error("missing first network command result before interruption")
			}
			// The provider has received the first command result, so its log is on disk.
			if err := (<-firstRun).Kill(); err != nil {
				t.Error(err)
			}
			return codex.Response{}, context.Canceled
		},
		func(r *http.Request, q codex.Request) (codex.Response, error) {
			checkContract(q)
			return author(r, q)
		},
	)
	answers["review"] = testdir.Check(testdir.NoFindings(), func(q codex.Request) { network.review(t, j, q) })
	model := testdir.ModelServer(t, testdir.ByModel(answers))
	run := childCLI(t, j.home, j.profile, model, "run", j.id)
	run.Env = append(run.Env, proxy...)
	var diagnostic strings.Builder
	run.Stderr = &diagnostic
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	_, waitChildren := trackRun(t, run.Process)
	firstRun <- run.Process
	if err := run.Wait(); err == nil || len(firstRun) != 0 {
		t.Fatalf("expected interruption after first command: %v\n%s", err, diagnostic.String())
	}
	waitChildren()
	c.call("POST", "/api/permissions", map[string]string{"action": "web", "effect": "deny", "target": "registry.npmjs.org"}, 200)
	c.call("POST", "/api/permissions", map[string]string{"action": "web", "effect": "deny", "target": "unneeded.test"}, 200)
	run = childCLI(t, j.home, j.profile, model, "run", j.id)
	run.Env = append(run.Env, proxy...)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	network.check(t)
	path := j.session(c, "implementer")
	var view session.Transcript
	c.get(path+"/transcript", &view)
	for _, part := range []session.Section{{Kind: "contract", Bytes: len(head.Load().Instructions)}, {Kind: "file", Name: "CLAUDE.md", Bytes: len(projectInstructions)}} {
		if !slices.ContainsFunc(view.Head, func(p session.HeadPart) bool { return p.Section == part }) {
			t.Fatalf("no part of %+v in %+v", part, view.Head)
		}
	}
	checkCommandResults(t, view)
	checkReportLines(t, c, path, note)
	var reviews []struct {
		Text  string
		Final bool
	}
	c.get(j.session(c, "reviewer")+"/reports", &reviews)
	if len(reviews) == 0 || reviews[0].Text != "지적 없음" || !reviews[0].Final {
		t.Fatalf("review report: %+v", reviews)
	}
}

func checkCommandResults(t *testing.T, view session.Transcript) {
	t.Helper()
	if len(view.Commands) != 8 {
		t.Fatalf("commands: %+v", view.Commands)
	}
	for _, cmd := range view.Commands {
		if _, err := time.Parse(time.RFC3339, cmd.At); err != nil {
			t.Fatal(err)
		}
	}
	checkNetworkCommands(t, view)
	denied, success, failure, missing, stopped, cut := view.Commands[1], view.Commands[2], view.Commands[3], view.Commands[4], view.Commands[5], view.Commands[7]
	checkNoResult(t, missing.Cut, missing.Exit, missing.Tail)
	if denied.NotRun != "background must be a boolean" || !strings.Contains(strings.Join(denied.Tail, "\n"), denied.NotRun) ||
		success.Exit == nil || *success.Exit != 0 || !slices.Contains(success.Tail, "edition-verified") ||
		failure.Exit == nil || *failure.Exit != 7 || stopped.Stopped != "timeout" || stopped.StopText != "시간 제한에 걸림" || !cut.Cut {
		t.Fatalf("command results: %+v", view.Commands)
	}
}

// A command whose folder is missing gets no exit code from the worker: the
// screen shows it without a result, not as running, and shows why.
func checkNoResult(t *testing.T, cut bool, exit *int, tail []string) {
	t.Helper()
	if !cut || exit != nil || !strings.HasPrefix(strings.Join(tail, "\n"), "error: ") {
		t.Fatalf("command without a result: cut %t, exit %v, output %q", cut, exit, tail)
	}
}

func checkReportLines(t *testing.T, c *testConsole, path, note string) {
	t.Helper()
	var reports []struct {
		At, Text string
		Final    bool
	}
	c.get(path+"/reports", &reports)
	if len(reports) != 2 || reports[0].Text != note || reports[0].Final || reports[1].Text != "edition ready" || !reports[1].Final {
		t.Fatalf("reports: %+v", reports)
	}
	first, err := time.Parse(time.RFC3339, reports[0].At)
	last, lastErr := time.Parse(time.RFC3339, reports[1].At)
	if err != nil || lastErr != nil || last.Before(first) {
		t.Fatalf("report times: %+v", reports)
	}
}

// Behavior 71: a selected file shows its patch and an oversized patch shows a readable prefix marked as truncated.
func TestConsoleFilePatch(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	for _, description := range []string{"Draft the chapter", "Revise the chapter"} {
		j.plan = append(j.plan, testdir.Call("spawn", "description", description), testdir.Call("wait"))
	}
	large := "Edition appendix\n" + strings.Repeat("A line in the appendix.\n", 14000) + "End of appendix\n"
	author := sync.OnceValue(func() testdir.Answer {
		work, err := filepath.Glob(filepath.Join(j.home, "theora-work", "*", "work"))
		if err != nil || len(work) != 1 {
			t.Errorf("expected one fixture workspace, found %v: %v", work, err)
			return func(*http.Request, codex.Request) (codex.Response, error) {
				return codex.Response{}, &testdir.HTTPError{Status: http.StatusBadRequest, Body: "workspace unavailable"}
			}
		}
		j.work = []codex.Item{
			testdir.Call("write", "path", filepath.Join(work[0], "appendix.txt"), "content", large),
			testdir.Call("shell", "command", "echo preface > preface.txt"),
			testdir.Call("shell", "command", "echo chapter >> chapter.txt"),
		}
		return testdir.Turns(j.workReply(), j.workReply(), j.workReply())
	})
	answers := j.answers()
	answers["author"] = func(r *http.Request, q codex.Request) (codex.Response, error) { return author()(r, q) }
	if err := taskRunner(t, j.home, j.profile, j.id, testdir.ByModel(answers))(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := startConsole(t, j.home, j.profile, "")
	var listing struct {
		Files []struct {
			Path string
			At   time.Time
		}
	}
	trace := traceSnapshotGit(t, j.home)
	c.get("/api/tasks/"+j.id+"/diff", &listing)
	trace()
	checkCopiedPath(t, c, "/api/tasks/"+j.id, "chapter.txt", j.repo)
	times := map[string]time.Time{}
	for _, file := range listing.Files {
		times[file.Path] = file.At
	}
	if times["appendix.txt"].IsZero() || !times["edition.txt"].After(times["appendix.txt"]) || times["chapter.txt"].Before(times["edition.txt"]) {
		t.Fatalf("write and snapshot times: %+v", times)
	}
	if times["preface.txt"].IsZero() || !times["preface.txt"].Before(times["chapter.txt"]) {
		t.Fatalf("expected the first piece's preface and last piece's chapter: %+v", times)
	}
	patch := func(file string) (string, bool) {
		var view struct {
			Patch     string
			Truncated bool
		}
		c.get("/api/tasks/"+j.id+"/diff?file="+file, &view)
		return view.Patch, view.Truncated
	}
	if p, cut := patch("edition.txt"); cut || !strings.Contains(p, "+First edition") || strings.Contains(p, "+Edition appendix") {
		t.Fatalf("edition patch: %.400s, truncated=%v", p, cut)
	}
	if p, cut := patch("appendix.txt"); !cut || !strings.Contains(p, "+Edition appendix") || strings.Contains(p, "+End of appendix") {
		t.Fatalf("appendix patch: %.400s, truncated=%v", p, cut)
	}
}

// Count actual Git commands during one console request using the fixture repository's Git config.
func traceSnapshotGit(t *testing.T, home string) func() {
	t.Helper()
	configs, err := filepath.Glob(filepath.Join(home, "projects", "*", "internal.git", "snapshot-empty-config"))
	if err != nil || len(configs) != 1 {
		t.Fatalf("snapshot Git config: %v (%v)", configs, err)
	}
	log := filepath.Join(testdir.New(t), "git-trace.jsonl")
	if _, err := testdir.Git(home, "config", "--file", configs[0], "trace2.eventTarget", filepath.ToSlash(log)); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var commands int
		for line := range strings.Lines(string(data)) {
			var record struct{ Event string }
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatal(err)
			}
			if record.Event == "start" {
				commands++
			}
		}
		t.Logf("one Task diff read invoked Git %d times for three pieces", commands)
		if commands == 0 || commands > 2 {
			t.Fatalf("one Task diff read invoked Git %d times for three pieces", commands)
		}
	}
}

// Behavior 72: status and the console show each round where a piece was implemented or reviewed.
func TestConsolePieceActivityAcrossRounds(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	c := startConsole(t, j.home, j.profile, "")
	const note = "판본 날짜를 넣어 주세요."
	started, release := make(chan struct{}), make(chan struct{})
	call := testdir.Call
	withUsage := func(res codex.Response, input, cached, output int) codex.Response {
		res.Usage = codex.Usage{Input: input, CachedInput: cached, Output: output}
		return res
	}
	run := taskRunner(t, j.home, j.profile, j.id, testdir.ByModel(map[string]testdir.Answer{
		"planner": testdir.Turns(
			testdir.Reply(call("spawn", "description", "판본 안내 작성"), call("wait"), call("spawn", "description", "파일 목록 작성"), call("wait"), call("propose_done", "reason", "안내 작성")),
			testdir.Reply(call("review", "piece", "p2", "focus", "목록 확인"), call("fix", "piece", "p1", "findings", []int{1}), call("wait"), call("propose_done", "reason", "날짜 확인")),
		),
		"author": testdir.Steps(
			testdir.Fixed(withUsage(testdir.Reply(call("write", "path", "edition.txt", "content", "초판"), call("report", "status", "done", "summary", "초판 안내")), 100, 20, 12)),
			testdir.Fixed(withUsage(testdir.Reply(call("write", "path", "files.txt", "content", "edition.txt"), call("report", "status", "done", "summary", "파일 목록")), 45, 5, 0)),
			testdir.Fixed(withUsage(testdir.CallReply("write", "path", "edition.txt", "content", "12월 9일 초판"), 200, 20, 12)),
			func(r *http.Request, _ codex.Request) (codex.Response, error) {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
					return codex.Response{}, r.Context().Err()
				}
				return withUsage(testdir.CallReply("report", "status", "done", "summary", "날짜 추가", "dispositions", []session.Disposition{{Number: 1, Action: "fixed", Cause: "날짜 누락", Reason: "안내에 날짜를 적음"}}), 300, 20, 12), nil
			},
		),
		"review": testdir.Turns(
			testdir.CallReply("report", "findings", []session.Finding{{Number: 1, Location: "edition.txt", Observation: note, Expected: "날짜 포함"}}),
			// The reviewer's provider does not report cache hits.
			func() codex.Response {
				res := withUsage(testdir.NoFindings(), 45, 5, 0)
				res.Usage.Known = codex.UsageKnown{Input: true, Output: true}
				return res
			}(),
			testdir.CallReply("report", "checks", []session.CauseCheck{{Number: 1, Closed: true, Reason: "날짜 확인"}}),
			testdir.NoFindings(),
		),
	}))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	var workers sync.WaitGroup
	workers.Go(func() { done <- run(ctx) })
	defer func() { cancel(); workers.Wait() }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("before revision: %v", err)
	}
	var detail struct {
		Summary store.TaskSummary
		Pieces  []store.PieceStatus
	}
	c.get("/api/tasks/"+j.id, &detail)
	if len(detail.Pieces) != 2 {
		t.Fatal(detail.Pieces)
	}
	checkPieceRoundUsage(t, detail.Pieces[0], "p1", "running", 80, 180)
	checkPieceRoundUsage(t, detail.Pieces[1], "p2", "done", 40, 45)
	out, err := childCLI(t, j.home, j.profile, "", "status", j.id).CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"조각 p1  회차 1, 2  진행 중", "조각 p2  회차 1, 2  완료", "조각 2 · 도는 것 1", "회차 2  입력 45 · 출력 0 · 적중률 —", "회차 1  입력 100 · 출력 12 · 적중률 20%", "회차 2  입력 200 · 출력 12 · 적중률 10%", "파일 목록 작성  입력 90 · 출력 0 · 적중률 11% (모름 1건)"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("missing %q in status: %s", want, out)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	c.get("/api/tasks/"+j.id, &detail)
	if detail.Summary.Reason != "passed" {
		t.Fatalf("ended Task reason: %q", detail.Summary.Reason)
	}
}

func checkPieceRoundUsage(t *testing.T, p store.PieceStatus, id, status string, first, second int64) {
	t.Helper()
	if p.ID != id || p.Status != status || !slices.Equal(p.Rounds, []int{1, 2}) ||
		p.UsageByRound[1].NewInput != first || p.UsageByRound[2].NewInput != second || p.Usage.NewInput != first+second {
		t.Fatalf("round activity for %s: %+v", id, p)
	}
}

func TestConsoleReviewArchive(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), map[string]any{"roles": allRoles(modelTarget("openai", "chat")), "task_defaults": map[string]string{"landing_mode": "review"}})
	j := consoleAddJob(t, home, profile, projectRepo(t))
	j.finish()
	c := startConsole(t, home, profile, "")
	c.waitCleanup()
	path := "/api/tasks/" + j.id
	var view struct {
		Review  struct{ ID string }
		Summary store.TaskSummary
	}
	c.get(path, &view)
	id := view.Review.ID
	if id == "" || view.Summary.Reason != "review_ready" {
		t.Fatal(view)
	}
	c.call("POST", path+"/archive", nil, 200)
	c.call("GET", path+"/diff?review=1", nil, 409)
	c.get(path, &view)
	if view.Review.ID != id {
		t.Fatal("changed review number")
	}
	for _, bad := range []any{map[string]int{"max_tokens": -1}, map[string]string{"max_seconds": "one"}, map[string]int{"unexpected": 1}} {
		c.call("POST", path+"/limits", bad, 400)
	}
	c.call("GET", "/api/tasks/T-900001/diff?review=1", nil, 404)
	c.call("POST", "/api/tasks/T-900001/limits", map[string]int{"max_seconds": 1}, 404)
	c.call("POST", path+"/apply", map[string]string{"review_id": "old"}, 409)
	c.call("POST", path+"/limits", map[string]int{"max_seconds": 300}, 200)
	// The review must remain readable without access to the user repository.
	hidden := j.repo + "-hidden"
	if err := os.Rename(j.repo, hidden); err != nil {
		t.Fatal(err)
	}
	var change struct{ Diffs []struct{ Patch string } }
	c.get(path+"/diff?review=1", &change)
	if err := os.Rename(hidden, j.repo); err != nil {
		t.Fatal(err)
	}
	if len(change.Diffs) != 1 || !strings.Contains(change.Diffs[0].Patch, "First edition") {
		t.Fatal(change)
	}
	c.call("POST", path+"/apply", map[string]string{"review_id": id}, 200)
	c.get(path, &view)
	if view.Summary.Reason != "passed" {
		t.Fatal(view)
	}
	c.call("POST", path+"/discard", map[string]string{"review_id": id}, 409)
}

func TestSRTConsoleInterruptedPush(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	for _, hook := range []string{"pre-receive", "post-receive"} {
		t.Run(hook, func(t *testing.T) { checkInterruptedPush(t, hook) })
	}
}
func checkInterruptedPush(t *testing.T, hook string) {
	j := consoleNewJob(t)
	git := func(repo string, args ...string) string {
		out, err := testdir.Git(repo, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	origin := filepath.Join(testdir.New(t), "remote.git")
	git(j.repo, "clone", "--bare", j.repo, origin)
	git(j.repo, "remote", "add", "origin", origin)
	old := git(j.repo, "rev-parse", "main")
	process := make(chan *os.Process, 1)
	var receives atomic.Int32
	url := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if receives.Add(1) == 1 {
			if err := (<-process).Kill(); err != nil {
				t.Error(err)
			}
		}
	})
	script := "#!/bin/sh\nnode -e \"fetch('" + url + "')\"\n"
	if hook == "pre-receive" {
		script += "exit 1\n"
	}
	if err := testdir.WriteProgram(filepath.Join(origin, "hooks", hook), []byte(script)); err != nil {
		t.Fatal(err)
	}
	command := childCLI(t, j.home, j.profile, testdir.ModelServer(t, j.answer()), "run", j.id)
	var log strings.Builder
	command.Stderr = &log
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	_, wait := trackRun(t, command.Process)
	process <- command.Process
	err := command.Wait()
	wait()
	if err == nil || receives.Load() != 1 || git(j.repo, "rev-parse", "main") != old {
		t.Fatal(err, log.String())
	}
	c := startConsole(t, j.home, j.profile, "")
	c.waitCleanup()
	path := "/api/tasks/" + j.id
	c.call("POST", path+"/archive", nil, 409)
	var view store.ConsoleDetail
	c.get(path, &view)
	if !view.Pending {
		t.Fatal("missing protection for pending changes")
	}
	var landing struct {
		Commit string `json:"commit_hash"`
	}
	if err := json.Unmarshal(view.Landing, &landing); err != nil {
		t.Fatal(err)
	}
	confirm := func(head string) error {
		return childCLI(t, j.home, j.profile, "", "task", "confirm-unpushed", j.id, landing.Commit, head).Run()
	}
	if confirm(landing.Commit) == nil {
		t.Fatal("cleared without evidence")
	}
	c.call("POST", path+"/archive", nil, 409)
	if hook == "pre-receive" {
		if git(origin, "rev-parse", "main") != old {
			t.Fatal("unexpected remote change")
		}
		if err := confirm(old); err != nil {
			t.Fatal(err)
		}
		c.call("POST", path+"/archive", nil, 200)
		return
	}
	j.finish()
	if receives.Load() != 1 || git(j.repo, "rev-parse", "main") != git(origin, "rev-parse", "main") {
		t.Fatal("interrupted push not recovered")
	}
	c.call("POST", path+"/archive", nil, 200)
}
