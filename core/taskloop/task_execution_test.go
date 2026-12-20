package taskloop_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 28: an implementer completes the file with the earlier correction after its context fills.
func TestTaskImplementerKeepsCorrection(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const correction = "Use saffron for the cover."
	f.coord = turns(respond(
		call("spawn", "description", "Finish the cover"), call("wait"),
		call("answer", "piece", "p1", "text", correction), call("wait"),
		call("propose_done", "reason", "cover finished"),
	))
	read := respond(call("read", "path", "base.txt"))
	read.Usage.Input = 990
	memo := "{\"plan\":\"finish the cover\",\"remaining\":[],\"findings\":[],\"blockers\":[],\"discarded\":[],\"decisions\":[],\"title\":\"cover\",\"decision\":\"\",\"history\":\"\",\"instructions\":[]}"
	f.impl = testdir.Steps(
		testdir.Fixed(respond(write("cover.txt", "First edition\nCover: blue"), call("ask", "question", "Which color should replace blue?"))),
		testdir.Check(read, func(q codex.Request) {
			if !testdir.ContainsText(q, correction) {
				t.Error("implementer did not receive the correction")
			}
		}),
		testdir.Check(testdir.Text(memo), func(q codex.Request) {
			if !testdir.ContainsText(q, "작업 메모를 JSON") {
				t.Error("missing compaction request")
			}
		}),
		testdir.Check(respond(call("edit", "path", "cover.txt", "old", "blue", "new", "saffron"), done()), func(q codex.Request) {
			if !testdir.ContainsText(q, "# 작업 메모") || !testdir.ContainsText(q, correction) {
				t.Error("compacted request did not retain the memo and correction")
			}
		}),
	)
	f.finish()
	if got := f.file("cover.txt"); got != "First edition\nCover: saffron" {
		t.Fatalf("cover: %q", got)
	}
}

// Behavior 29: a replacement coordinator finishes the work in progress according to the original request.
func TestTaskCoordinatorHandoff(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Outcome = "Publish the indigo edition."
	spawn := call("spawn", "description", "Write the edition label", "wait", true)
	f.coord = testdir.Steps(
		testdir.Fixed(respond(spawn)),
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			if !strings.Contains(testdir.ToolOutput(q, spawn.CallID), "Which edition") {
				t.Error("spawn lost the pending question")
			}
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: "{\"error\":{\"code\":\"context_length_exceeded\",\"message\":\"context window full\"}}"}
		},
		testdir.Check(respond(call("answer", "piece", "p1", "text", "Finish in indigo.", "wait", true), call("propose_done", "reason", "edition ready")), func(q codex.Request) {
			if !testdir.ContainsText(q, "Which edition") || !testdir.ContainsText(q, f.task.Outcome) {
				t.Error("replacement coordinator did not receive the pending question and original outcome")
			}
		}),
	)
	f.impl = testdir.Steps(
		testdir.Fixed(respond(call("ask", "question", "Which edition should I write?"))),
		testdir.Check(respond(write("edition.txt", "indigo"), done()), func(q codex.Request) {
			if !testdir.ContainsText(q, "Finish in indigo.") {
				t.Error("implementer did not receive the answer")
			}
		}),
	)
	f.finish()
	if got := f.file("edition.txt"); got != "indigo" {
		t.Fatalf("edition: %q", got)
	}
}

// A failed proposal starts a new round even within the replacement session.
func TestTaskCoordinatorNoProgressStops(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	idle := testdir.Text("I cannot proceed.")
	f.coord = turns(idle, idle, idle, gatePropose(call("propose_done", "reason", "document ready")),
		idle, idle, idle, idle, idle, idle)
	f.review = turns(respond(call("report", "findings", []session.Finding{{
		Number: 1, Location: "document.txt", Observation: "draft only", Expected: "publish the full document",
	}})))
	received := gateRecord(&f.coord)
	f.finish()
	got := f.result()
	log := f.log.String()
	if got.Reason != "no_progress" || got.Round != 2 || !strings.Contains(got.Detail, "조율자") ||
		!strings.Contains(got.Detail, "propose_done") || !strings.Contains(log, got.Detail) ||
		strings.Count(log, "harness: 조율자 세션 교체") != 2 || len(received()) != 10 {
		t.Fatalf("expected one replacement per round, then a stop: %+v\n%s", got, log)
	}
}

// Behavior 30: persistent model failures identify the affected piece and the reason it failed.
func TestTaskPieceModelFailure(t *testing.T) {
	t.Parallel()
	t.Run("subscription registry unavailable", checkRegistryPieceFailure)
	f := newTask(t)
	const piece = "Write the migration notes"
	f.coord = turns(respond(call("spawn", "description", piece), call("wait"), call("propose_done", "reason", "inspect candidate")))
	f.impl = func(*http.Request, codex.Request) (codex.Response, error) {
		return codex.Response{}, &testdir.HTTPError{Status: 503, Header: http.Header{"Retry-After": {"0"}}}
	}
	runErr := f.run()
	details, err := f.opts.Store.ConsoleDetail(t.Context(), f.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range details.Pieces {
		var p struct {
			Description string
			Report      struct{ Detail string }
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Description == piece && strings.Contains(p.Report.Detail, "retry limit") {
			return
		}
	}
	t.Fatalf("no retry failure for %q in %s (run: %v)", piece, details.Pieces, runErr)
}

func checkRegistryPieceFailure(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	// The planner uses a key, but this model is only available by subscription.
	for _, suffix := range []string{"-2", "-3"} {
		testdir.Write(t, filepath.Join(f.opts.Profile, ".theora", "secrets", "codex-auth"+suffix+".json"),
			`{"provider":"codex","account_id":"member","access_token":"access","refresh_token":"refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	}
	var online atomic.Bool
	var queries atomic.Int32
	const piece = "Write the migration notes"
	wait := call("wait")
	planner := testdir.Steps(
		testdir.Fixed(respond(call("spawn", "description", piece), wait)),
		testdir.Check(respond(call("spawn", "description", "Retry after recovery"), call("wait"), call("propose_done", "reason", "ready")), func(q codex.Request) {
			if !strings.Contains(testdir.ToolOutput(q, wait.CallID), "registry.npmjs.org") || queries.Load() != 1 {
				t.Errorf("planner missed the failure or requested the registry %d times", queries.Load())
			}
			online.Store(true)
		}),
	)
	author := func(r *http.Request, req codex.Request) (codex.Response, error) {
		if r.Host == "chatgpt.com" {
			const contract = "당신은 Task의 한 조각을 맡은 구현자다"
			if len(req.Items) == 0 || req.Items[0].Role != "developer" || !strings.Contains(req.Items[0].Text, contract) || strings.Contains(req.Instructions, contract) {
				t.Error("missing or duplicated developer contract in the subscription request")
			}
			return f.impl(r, req)
		}
		return codex.Response{}, &testdir.HTTPError{Status: 404, Body: `{"error":{"code":"model_not_found"}}`}
	}
	reply := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{
		"planner": planner, "author": author, "review": f.review,
	}))
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "api.openai.com" && r.URL.Path == "/v1/models" {
			w.Write([]byte(`{"data":[{"id":"planner"},{"id":"author"},{"id":"review"}]}`))
			return
		}
		if r.Host == "registry.npmjs.org" && r.URL.Path == "/@openai/codex/latest" {
			queries.Add(1)
			if !online.Load() {
				http.Error(w, "offline", 503)
				return
			}
			w.Write([]byte(`{"version":"1.8.42"}`))
			return
		}
		reply(w, r)
	})
	client, err := testdir.ModelClient(server)
	if err != nil {
		t.Fatal(err)
	}
	f.opts.Client = client
	f.finish()
	if result := f.result(); result.Reason != "passed" || queries.Load() != 2 {
		t.Fatalf("registry requests %d, Task result %+v", queries.Load(), result)
	}
	details, err := f.opts.Store.ConsoleDetail(t.Context(), f.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range details.Pieces {
		var p struct {
			Description string
			Report      struct{ Status, Detail string }
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Description == piece && p.Report.Status == "error" && strings.Contains(p.Report.Detail, "https://registry.npmjs.org/@openai/codex/latest") && strings.Contains(p.Report.Detail, "503") {
			return
		}
	}
	t.Fatalf("missing registry failure in %s", details.Pieces)
}

// Behavior 31: rollback restores the selected file version and is refused while another piece is active.
func TestTaskRollback(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.impl = turns(respond(write("chapter.txt", "keep this version"), done()), respond(write("chapter.txt", "failed attempt"), call("ask", "question", "Keep experimenting?")), respond(done()))
	const choose = "select the earlier draft"
	var snapshot string
	var refused codex.Item
	firstWait := call("wait")
	f.coord = testdir.Steps(
		testdir.Fixed(respond(call("spawn", "description", "Draft the chapter"), firstWait)),
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			var event struct {
				Piece  string
				Report struct {
					EndSnapshot string `json:"end_snapshot"`
				}
			}
			out := testdir.ToolOutput(q, firstWait.CallID)
			if err := json.NewDecoder(strings.NewReader(out)).Decode(&event); err != nil || event.Piece != "p1" || len(event.Report.EndSnapshot) != 40 {
				t.Errorf("expected p1 end_snapshot in first wait result: %q (%v)", out, err)
				return codex.Response{}, &testdir.HTTPError{Status: http.StatusBadRequest, Body: "missing p1 snapshot in first wait result"}
			}
			snapshot = event.Report.EndSnapshot
			refused = call("rollback", "snapshot", snapshot)
			return respond(call("spawn", "description", "Try another ending"), call("wait")), nil
		},
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			if !testdir.ContainsText(q, "Keep experimenting?") {
				t.Error("missing active piece question")
			}
			return respond(refused), nil
		},
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			if !strings.Contains(testdir.ToolOutput(q, refused.CallID), "active pieces") {
				t.Error("rollback was not refused while the piece was active")
			}
			return respond(call("answer", "piece", "p2", "text", choose), call("wait")), nil
		},
		func(_ *http.Request, _ codex.Request) (codex.Response, error) {
			return respond(call("rollback", "snapshot", snapshot), call("propose_done", "reason", "earlier draft restored")), nil
		},
	)
	f.finish()
	if got := f.file("chapter.txt"); got != "keep this version" {
		t.Fatalf("restored chapter: %q", got)
	}
}

// Behavior 33: a Task that repeatedly fails in the same way stops for lack of progress.
func TestTaskRepeatedFailureStops(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	proposals := []codex.Response{respond(call("spawn", "description", "write draft"), call("wait"), call("propose_done", "reason", "draft ready"))}
	for range 6 {
		proposals = append(proposals, respond(call("propose_done", "reason", "same draft")))
	}
	f.coord = turns(proposals...)
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: "git grep -q ready HEAD -- bibliography.txt"}}}, map[string]string{"bibliography.txt": "ready"})
	f.impl = turns(respond(write("bibliography.txt", "draft"), done()))
	received := gateRecord(&f.coord)
	f.finish()
	if got := f.result(); got.Reason != "no_progress" || !strings.Contains(got.Detail, "분할") {
		t.Fatalf("termination: %s %s", got.Reason, got.Detail)
	}
	if !slices.ContainsFunc(received(), func(q codex.Request) bool { return testdir.ContainsText(q, `"same_failure"`) }) {
		t.Fatal("coordinator did not receive the repeated check failure")
	}
	log := f.log.String()
	for _, stage := range []string{"feedback", "new_session", "split", "stop"} {
		var found bool
		_, log, found = strings.Cut(log, "harness: "+stage+" (")
		if !found {
			t.Fatalf("missing intervention %s in run output", stage)
		}
	}
	checkFinishedFiles(t, f.result().Dir)
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "무진전으로 끝난") {
		t.Fatalf("run after giving up: %v", err)
	}
}

// Alternate a failed check with a rejected review, then repeat both on new trees.
func TestTaskAlternatingFailuresStop(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	runs := filepath.Join(f.root, "runs.txt")
	path, err := json.Marshal(runs)
	if err != nil {
		t.Fatal(err)
	}
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: "node check.cjs"}}}, map[string]string{
		"document.txt": "base",
		"check.cjs":    "const fs = require('fs'), text = fs.readFileSync('document.txt','utf8'); fs.appendFileSync(" + string(path) + ", text+' '); if (text === 'draft') process.exit(1)",
	})
	var proposals []codex.Response
	var calls []codex.Item
	var edits []codex.Response
	for i, text := range []string{"draft", "ready", "draft", "ready", "draft", "ready"} {
		proposal := call("propose_done", "reason", text)
		calls = append(calls, proposal)
		proposals = append(proposals, gatePropose(proposal))
		files := []codex.Item{write("document.txt", text)}
		if i >= 4 {
			files = append(files, write("unrelated.txt", "new"))
		}
		edits = append(edits, respond(append(files, done())...))
	}
	f.coord, f.impl = turns(proposals...), turns(edits...)
	issue := session.Finding{Number: 7, Location: "document.txt", Observation: "missing title", Expected: "include title"}
	repeated := issue
	repeated.Number, repeated.Reraises = 9, 7
	f.review = turns(respond(call("report", "findings", []session.Finding{issue})), respond(call("report", "findings", []session.Finding{repeated})))
	coord, reviews := gateRecord(&f.coord), gateRecord(&f.review)
	f.finish()
	if result := f.result(); result.Reason != "no_progress" || result.Round != 6 {
		t.Fatalf("alternating failures: %+v", result)
	}
	data, err := os.ReadFile(runs)
	if err != nil || string(data) != "base draft ready draft ready " || len(reviews()) != 2 {
		t.Fatalf("unexpected executions: checks %q (%v), reviews %d", data, err, len(reviews()))
	}
	checkAlternatingVerdicts(t, coord(), calls)
}

func checkAlternatingVerdicts(t *testing.T, requests []codex.Request, calls []codex.Item) {
	t.Helper()
	back := gateRejected(t, requests, calls[2].CallID)
	if back.PreviousCheckRound != 1 || back.Count != 1 || len(back.Failed) != 1 || !slices.Contains(back.Signals, "returned_to_tree") || !slices.Contains(back.Signals, "same_failure") {
		t.Fatalf("return to failed checks: %+v", back)
	}
	if len(back.Attempts) != 2 || back.Attempts[0].Round != 1 || !slices.Contains(back.Attempts[0].Pieces, "p1") {
		t.Fatalf("feedback lost the matching attempt: %+v", back.Attempts)
	}
	changed := gateRejected(t, requests, calls[4].CallID)
	if changed.PreviousCheckRound != 0 || changed.Count != 3 || !slices.Equal(changed.Signals, []string{"same_failure"}) {
		t.Fatalf("recurring checks on new tree: %+v", changed)
	}
}

// Behavior 34: a failure to save work stops subsequent work and the run command reports the cause.
func TestTaskRecordingFailureStops(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	key, err := taskloop.ProjectKey(f.task.Repo)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(f.opts.Home, "projects", key, "internal.git")
	const next = "Prepare the release notes"
	f.coord = turns(respond(call("spawn", "description", "Draft the chapter"), call("wait"),
		call("decide", "situation", "Chapter recorded", "choice", next, "reason", "Ready to publish")))
	f.impl = func(_ *http.Request, _ codex.Request) (codex.Response, error) {
		ref, err := testdir.Git(archive, "for-each-ref", "--format=%(refname)", "refs/theora/"+f.task.ID+"/*/snapshots")
		if err != nil || !strings.HasPrefix(ref, "refs/theora/") || strings.ContainsAny(ref, "\r\n") {
			t.Errorf("snapshot to lock: %q (%v)", ref, err)
			return codex.Response{}, &testdir.HTTPError{Status: http.StatusBadRequest, Body: "fixture could not prepare the snapshot operation"}
		}
		if err := os.WriteFile(filepath.Join(archive, filepath.FromSlash(ref)+".lock"), nil, 0600); err != nil {
			t.Error(err)
			return codex.Response{}, &testdir.HTTPError{Status: http.StatusBadRequest, Body: "fixture could not prepare the snapshot operation"}
		}
		return respond(write("chapter.txt", "first edit"), write("followup.txt", "later edit"), done()), nil
	}
	err = f.run()
	// The run names the snapshot it could not save; "lock" alone would also match "blocked".
	if err == nil || !strings.Contains(err.Error(), "import snapshot") || !strings.Contains(err.Error(), "cannot lock ref") {
		t.Fatalf("run termination: %v", err)
	}
	if strings.Contains(f.log.String(), next) {
		t.Fatal("the coordinator continued after the recording failure")
	}
}

// A decision and a checked source path reach the next owner and the reviewer
// even when the coordinator waits for the first piece in the answer itself.
func TestTaskSharesVerifiedWork(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const path = "book/cover.txt"
	const reason = "Only the title is public."
	const summary = "Use book/cover.txt for the printed title."
	const check = "git hash-object book/cover.txt"
	answer := call("answer", "piece", "p1", "text", "Print the title.", "reason", reason, "wait", true)
	f.coord = testdir.Steps(
		testdir.Fixed(respond(call("spawn", "description", "prepare title"), call("wait"), answer)),
		testdir.Check(respond(call("review", "piece", "p1", "focus", "title only"), call("spawn", "description", "publish the book"), call("wait"), call("propose_done", "reason", "ready")), func(q codex.Request) {
			if !strings.Contains(testdir.ToolOutput(q, answer.CallID), summary) {
				t.Error("answer did not deliver the next completion")
			}
		}),
	)
	search := call("search", "pattern", "^Cover:", "glob", "*.txt", "context_lines", 1)
	read := call("read", "path", path, "start_line", 2, "end_line", 2)
	bad := call("edit", "path", path, "edits", []map[string]string{{"old": "Draft", "new": "Broken"}, {"old": "missing", "new": "!"}})
	shared := func(q codex.Request) {
		for _, text := range []string{summary, reason, check, "\"exit_code\":0"} {
			if !testdir.ContainsText(q, text) {
				t.Errorf("missing evidence %q", text)
			}
		}
	}
	f.impl = testdir.Steps(
		testdir.Fixed(respond(write(path, "Draft\nCover: Blue\n"), call("ask", "question", "What should we publish?"))),
		testdir.Fixed(respond(bad, search, read)),
		func(_ *http.Request, q codex.Request) (codex.Response, error) {
			if !strings.HasPrefix(testdir.ToolOutput(q, bad.CallID), "error:") || !strings.Contains(testdir.ToolOutput(q, search.CallID), path+":2:Cover: Blue") {
				t.Error("failed batch or missing search result")
			}
			got := testdir.ToolOutput(q, read.CallID)
			_, tail, _ := strings.Cut(got, "read_id=")
			var id int
			if _, err := fmt.Sscanf(tail, "%d", &id); err != nil || !strings.Contains(got, "2:Cover: Blue") || strings.Contains(got, "Draft") {
				t.Errorf("range %q", got)
			}
			patch := call("edit", "path", path, "read_id", id, "patch", []map[string]any{{"start_line": 2, "end_line": 2, "new": "Cover: Green"}})
			result := testdir.ToolOutput(q, search.CallID)
			_, ref, _ := strings.Cut(result, "read_id=")
			var source int
			if _, err := fmt.Sscanf(ref, "%d", &source); err != nil || !strings.Contains(result, path+":1-Draft") {
				t.Errorf("missing search context: %q", result)
			}
			title := call("edit", "path", path, "read_id", source, "patch", []map[string]any{{"start_line": 1, "end_line": 1, "new": "Final"}})
			return respond(patch, title, call("shell", "command", check, "verify", true), call("report", "status", "done", "summary", summary)), nil
		},
		testdir.Check(respond(write("document.txt", "Ready"), done()), shared),
	)
	f.review = testdir.Check(testdir.NoFindings(), shared)
	f.finish()
	if got := f.file(path); got != "Final\nCover: Green\n" {
		t.Fatalf("published cover: %q", got)
	}
}

func TestTaskWaitForNewOutput(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	start := call("shell", "command", `node -e "let n=0;const timer=setInterval(()=>{process.stdout.write('.');process.stderr.write('!');if(++n===3){clearInterval(timer);console.log('ready to publish')}},350)"`, "background", true)
	output := call("shell_output", "id", 1)
	pipe := call("shell", "command", `node -e "process.stdin.pipe(process.stdout)"`, "stdin", "line1\nline2\n")
	multi := call("shell", "command", "echo one\necho two")
	f.impl = testdir.Steps(testdir.Fixed(respond(start, output, pipe, multi)), testdir.Check(respond(write("document.txt", "Published."), done()), func(q codex.Request) {
		if got := testdir.ToolOutput(q, output.CallID); !strings.Contains(got, "...ready to publish") || !strings.Contains(got, "!!!") {
			t.Errorf("early empty poll: %s", got)
		}
		if got := testdir.ToolOutput(q, pipe.CallID); !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
			t.Errorf("stdin pipe output: %s", got)
		}
		if got := testdir.ToolOutput(q, multi.CallID); !strings.Contains(got, "one") || !strings.Contains(got, "two") {
			t.Errorf("multi-line shell output: %s", got)
		}
	}))
	f.finish()
}
