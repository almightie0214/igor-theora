package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func landingFixture(t *testing.T, review, design, definition, checker bool) *fixture {
	tasks := oneTask()
	if review {
		tasks = append(tasks, graph.Task{ID: "t2", Touches: []string{"t2.txt"}})
	}
	f := newFixture(t, tasks, nil)
	if design {
		updateDesign(t, f, "착륙 뒤 앱의 Task 표를 확인한다.\n")
	}
	if definition {
		f.base = f.commit(map[string]string{"theora.check.json": `{"run_allow":[["fixture"]]}`})
		f.moveMain(f.base)
	}
	if checker {
		f.deps.Roles.Checker = Role{Provider: "codex", Model: "checker", ContextTokens: 166667}
	}
	f.e = New(f.deps)
	return f
}

func caseCheckRequestBeforeCompletion(t *testing.T) {
	t.Parallel()
	for _, review := range []bool{false, true} {
		t.Run(map[bool]string{false: "merge", true: "goal-review"}[review], func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, review, true, true, true)
			last, stage := "t1", "merge"
			if review {
				last, stage = "goal-review", "goal_review"
			}
			executionSQL(t, f, `CREATE TRIGGER hold_done BEFORE UPDATE OF status ON tasks
				WHEN NEW.id='`+last+`' AND NEW.status='done'
				BEGIN SELECT RAISE(ABORT,'hold landing completion'); END`)
			waitLandingError(t, f, "hold landing completion")
			requests := landingRequests(t, f)
			if len(requests) != 1 || f.task(last).Status == graph.Done {
				t.Fatalf("request must precede completion: %+v %+v", requests, f.task(last))
			}
			run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: last}, stage)
			if err != nil || run.Status != "succeeded" || requests[0].RunID != run.ID {
				t.Fatalf("request not on durable completion run: %+v %+v %v", requests, run, err)
			}
			checkLandingPending(t, f, 0)
			f.cancel()
			f.waitJobs()
			f.ctx, f.cancel = context.WithCancel(f.waitCtx)
			t.Cleanup(f.cancel)
			executionSQL(t, f, "DROP TRIGGER hold_done")
			f.e = New(f.deps)
			f.done()
			checkLandingPending(t, f, 1)
			if after := landingRequests(t, f); len(after) != 1 || after[0].Seq != requests[0].Seq {
				t.Fatalf("restart duplicated request: %+v", after)
			}
		})
	}
}

func caseCheckRequestConditions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                             string
		design, definition, checker, fix bool
	}{
		{name: "no definition", design: true, checker: true},
		{name: "no design", definition: true, checker: true},
		{name: "checker off", design: true, definition: true},
		{name: "linked fix without design", definition: true, checker: true, fix: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, false, tc.design, tc.definition, tc.checker)
			if tc.fix {
				id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", StartedAt: f.clock.Now()})
				if err != nil {
					t.Fatal(err)
				}
				if err := f.db.AppendEvent(f.ctx, id, "note", `{"fix_goal":"g1"}`, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				if err := f.db.FinishRun(f.ctx, id, "succeeded", "", `{"cards":[]}`, store.Usage{}, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			f.done()
			want := 0
			if tc.fix {
				want = 1
			} else {
				requireText(t, f.log.String(), "landing check: none g1")
			}
			if got := landingRequests(t, f); len(got) != want {
				t.Fatalf("request conditions: %+v", got)
			}
			checkLandingPending(t, f, want)
		})
	}
}

func caseCheckAlreadyDone(t *testing.T) {
	t.Parallel()
	f := landingFixture(t, false, true, true, false)
	f.done()
	f.waitJobs()
	f.deps.Roles.Checker = Role{Provider: "codex", Model: "checker", ContextTokens: 166667}
	f.e = New(f.deps)
	f.tick()
	if got := landingRequests(t, f); len(got) != 0 {
		t.Fatalf("historical Goal requested: %+v", got)
	}
	checkLandingPending(t, f, 0)
}

type checkReadGit struct {
	Git
	cause error
}

func (g checkReadGit) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	if name == "theora.check.json" {
		return nil, g.cause
	}
	return g.Git.FileAt(ctx, commit, name)
}

func caseCheckDefinitionReadFailure(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"definition read", "request write"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, false, true, true, true)
			cause := "check boundary failed"
			if source == "definition read" {
				f.e.deps.Git = checkReadGit{Git: f.git, cause: errors.New(cause)}
			} else {
				executionSQL(t, f, `CREATE TRIGGER reject_check BEFORE INSERT ON events
					WHEN json_extract(NEW.payload,'$.landing_check_request') IS NOT NULL
					BEGIN SELECT RAISE(ABORT,'check boundary failed'); END`)
			}
			waitLandingError(t, f, cause)
			if f.task("t1").Status == graph.Done || len(landingRequests(t, f)) != 0 {
				t.Fatal("check boundary failure did not block completion")
			}
			f.waitJobs()
			if source == "request write" {
				executionSQL(t, f, "DROP TRIGGER reject_check")
			}
			f.e = New(f.deps)
			f.done()
			checkLandingPending(t, f, 1)
		})
	}
}

func caseCheckDefinitionAtMergedHead(t *testing.T) {
	t.Parallel()
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "checkout only", true: "added by Task"}[committed], func(t *testing.T) {
			t.Parallel()
			f := landingFixture(t, false, true, false, true)
			definition := `{"run_allow":[["fixture"]]}`
			f.write("theora.check.json", definition)
			if committed {
				f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
					return writeSubmit("theora.check.json", definition), nil
				})
			}
			f.done()
			want := 0
			if committed {
				want = 1
			}
			checkLandingPending(t, f, want)
		})
	}
}

func waitLandingError(t *testing.T, f *fixture, text string) {
	for {
		if err := f.e.Tick(f.ctx); err != nil {
			if !strings.Contains(err.Error(), text) {
				t.Fatalf("unexpected completion failure: %v", err)
			}
			return
		}
		select {
		case <-f.woken:
		case <-f.ctx.Done():
			t.Fatalf("completion failure did not arrive: %s", f.log.String())
		}
	}
}

func landingRequests(t *testing.T, f *fixture) []store.Event {
	var requests []store.Event
	tasks, err := f.db.Tasks(f.ctx, f.goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		for _, run := range f.runs(task.ID) {
			events, err := f.db.Events(f.ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				var note struct {
					Goal string `json:"landing_check_request"`
				}
				if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Goal == f.goalID {
					requests = append(requests, event)
				}
			}
		}
	}
	return requests
}

func checkLandingPending(t *testing.T, f *fixture, want int) {
	pending, err := f.db.PendingChecks(f.ctx)
	if err != nil || len(pending) != want {
		t.Fatalf("pending checks: %+v, want %d: %v", pending, want, err)
	}
	if want == 1 && pending[0].GoalID != f.goalID {
		t.Fatalf("wrong requested Goal: %+v", pending)
	}
}

func newCheckFixture(t *testing.T, definition string, review ...bool) *fixture {
	f := landingFixture(t, len(review) > 0 && review[0], true, false, false)
	f.base = f.commit(map[string]string{"theora.check.json": definition})
	f.moveMain(f.base)
	f.done()
	f.waitJobs()
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "merge")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.RequestCheck(f.ctx, run.ID, "g1", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.write(".theora/roles/checker/agent.md", strings.Repeat("Check the landed application, never edit its code. ", 180))
	f.deps.Roles.Checker = Role{Provider: "codex", Model: "checker", ContextTokens: 166667}
	f.e = New(f.deps)
	return f
}

func checkRuns(t *testing.T, f *fixture) []store.Run {
	runs, err := f.db.Runs(f.waitCtx, checkRef(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func finishCheck(t *testing.T, f *fixture) store.Run {
	j := f.e.check
	if j == nil {
		t.Fatal("check job was not started")
	}
	if err := waitBackground(f.waitCtx, j); err != nil {
		t.Fatal(err)
	}
	if err := collectBackground(&f.e.check); err != nil {
		t.Fatal(err)
	}
	runs := checkRuns(t, f)
	return runs[len(runs)-1]
}

type checkServer struct {
	done   chan struct{}
	once   sync.Once
	server *httptest.Server
}

func (s *checkServer) Done() <-chan struct{} { return s.done }
func (s *checkServer) Stop() error {
	s.once.Do(func() {
		if s.server != nil {
			s.server.Close()
		}
		close(s.done)
	})
	return nil
}

func caseCheckRunEvidence(t *testing.T) {
	t.Parallel()
	f := newCheckFixture(t, `{"run_allow":[["fixture"]],"serve":{"argv":["fixture","{port}"],"url":"http://127.0.0.1:{port}"}}`)
	ready, entered, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	process := &checkServer{done: make(chan struct{})}
	t.Cleanup(func() { _ = process.Stop() })
	f.e.deps.startCheckProcess = func(ctx context.Context, tree string, argv []string, _ map[string]string, out io.Writer) (checkProcess, error) {
		if tree != f.e.checkTree() || strings.Contains(argv[1], "{port}") {
			return nil, errors.New("wrong serve inputs")
		}
		listener, err := net.Listen("tcp", "127.0.0.1:"+argv[1])
		if err != nil {
			return nil, err
		}
		process.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			once.Do(func() { close(ready) })
			w.WriteHeader(http.StatusOK)
		}))
		process.server.Listener = listener
		process.server.Start()
		_, err = io.WriteString(out, "serve fixture ready\n")
		return process, err
	}
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	f.e.deps.Screenshot = func(_ context.Context, url, path string, w, h int) error {
		if !strings.HasPrefix(url, process.server.URL) {
			return errors.New("wrong capture URL")
		}
		return os.WriteFile(path, pixels.Bytes(), 0600)
	}
	merged := f.task("t1").MergedCommit
	f.provider.set("check/checker", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			select {
			case <-ready:
			default:
				return codex.Response{}, errors.New("checker started before HTTP response")
			}
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			requireText(t, req.Items[0].Text, "착륙 뒤 앱의 Task 표", merged, "run_allow", process.server.URL)
			_, raw, _ := strings.Cut(req.Items[0].Text, "Registered Goal JSON:\n")
			raw, rest, _ := strings.Cut(raw, "\n\n# Design\n")
			var card map[string]any
			if err := json.Unmarshal([]byte(raw), &card); err != nil || briefJSON(card) != `{"id":"g1","related_goals":[],"spec":"Offline task lifecycle","tasks":[{"allowed":[],"deps":[],"id":"t1","spec":"Implement t1","title":"t1","touches":["t1.txt"]}],"title":"Fixture"}` || !strings.HasPrefix(rest, "착륙 뒤 앱의 Task 표를 확인한다.\n\n\n# Merged commits\n") {
				t.Error("registered Goal JSON or design changed", raw, rest, err)
				return codex.Response{}, errors.New("invalid registered Goal packet")
			}
			return response(toolCall("look", agent.LookRequest{URL: process.server.URL})), nil
		}
		if n == 1 {
			found := false
			for _, item := range req.Items {
				for _, img := range item.Images {
					if bytes.Equal(img.Data, pixels.Bytes()) {
						found = true
					}
				}
			}
			if !found {
				return codex.Response{}, errors.New("look image not delivered")
			}
			return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{{Item: "Task 표", Result: "pass", Reason: "화면 확인", Evidence: []string{"look-1.png"}}}})), nil
		}
		return codex.Response{}, errors.New("unexpected checker request")
	})
	if _, err := f.db.Task(f.ctx, checkRef()); !errors.Is(err, store.ErrTaskNotFound) {
		t.Fatalf("premature reserved task: %v", err)
	}
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.tick()
	if runs := checkRuns(t, f); len(runs) != 1 || !f.e.readWorkersActive() || !slices.Contains(f.e.waitingRuns(), runs[0].ID) {
		t.Fatalf("check ownership: %+v", runs)
	}
	close(release)
	run := finishCheck(t, f)
	assertCheckEvidence(t, f, run, process)
}

func assertCheckEvidence(t *testing.T, f *fixture, run store.Run, process *checkServer) {
	if run.Status != "succeeded" || run.Usage.Input == 0 {
		t.Fatalf("check result: %+v", run)
	}
	select {
	case <-process.done:
	default:
		t.Fatal("serve was not stopped")
	}
	for _, name := range []string{"look-1.png", "serve.log", "report.md"} {
		data, err := os.ReadFile(filepath.Join(f.e.checkEvidence("g1", run.ID), name))
		if err != nil || len(data) == 0 {
			t.Fatalf("missing evidence %s: %v", name, err)
		}
		if name == "report.md" {
			requireText(t, string(data), "Task 표", "pass", "화면 확인", "look-1.png")
		}
	}
	if _, err := os.Stat(f.e.checkTree()); !os.IsNotExist(err) {
		t.Fatalf("tree not removed: %v", err)
	}
	checkLandingPending(t, f, 0)
	requireNoCheckFix(t, f)
}

func requireNoCheckFix(t *testing.T, f *fixture) {
	goals, err := f.db.Goals(f.ctx)
	if err != nil || len(goals) != 1 {
		t.Fatalf("registered an unwanted fix: %+v %v", goals, err)
	}
}

func caseCheckAppStart(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, definition string }{
		{"unknown", `{"run_allow":[],"typo":true}`},
		{"empty argv", `{"run_allow":[[]]}`},
		{"early exit", `{"run_allow":[],"serve":{"argv":["fixture"],"url":"http://127.0.0.1:{port}"}}`},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			f := newCheckFixture(t, row.definition)
			f.e.deps.startCheckProcess = func(_ context.Context, _ string, _ []string, _ map[string]string, out io.Writer) (checkProcess, error) {
				p := &checkServer{done: make(chan struct{})}
				_, err := io.WriteString(out, strings.Repeat("earlier log ", 300)+"\nstartup diagnostic")
				_ = p.Stop()
				return p, err
			}
			f.tick()
			run := finishCheck(t, f)
			var result checkResult
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				t.Fatal(err)
			}
			if run.Status != "succeeded" || len(result.Items) != 1 || result.Items[0].Item != "앱 시작" || result.Items[0].Result != "fail" || f.provider.count("check/checker") != 0 {
				t.Fatalf("app failure: %+v %+v", run, result)
			}
			if row.name == "early exit" {
				requireText(t, result.Items[0].Reason, "startup diagnostic")
			}
		})
	}
}

func caseCheckRunFailures(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"failed", "interrupted", "auth"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := newCheckFixture(t, `{"run_allow":[]}`)
			entered := make(chan struct{}, 1)
			f.provider.set("check/checker", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
				if kind == "auth" {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "checker denied"}
				}
				if kind == "interrupted" && n == 0 {
					entered <- struct{}{}
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
				return codex.Response{}, errors.New("checker failed")
			})
			f.tick()
			if kind == "interrupted" {
				awaitSignal(t, f.waitCtx, entered)
				f.e.check.cancel()
			}
			run := finishCheck(t, f)
			if kind == "auth" {
				if run.Failure != graph.ProviderRejected || f.e.canStart() || f.e.authRole().Model != "checker" {
					t.Fatalf("checker auth pause: %+v %s", run, f.log.String())
				}
				return
			}
			if kind == "interrupted" && run.Failure != graph.Interrupted {
				t.Fatal(run)
			}
			if kind == "failed" {
				requireText(t, run.Result, "checker failed")
			}
			checkLandingPending(t, f, 1)
			f.tick()
			finishCheck(t, f)
			if kind == "interrupted" {
				checkLandingPending(t, f, 1)
				f.tick()
				finishCheck(t, f)
			}
			checkLandingPending(t, f, 0)
			f.tick()
			want := 2
			if kind == "interrupted" {
				want = 3
			}
			if runs := checkRuns(t, f); len(runs) != want {
				t.Fatalf("abandoned request reopened: %+v", runs)
			}
		})
	}
}

func caseCheckLookAccess(t *testing.T) {
	t.Parallel()
	t.Run("images", checkLookImages)
	f := newFixture(t, oneTask(), nil)
	temp := t.TempDir()
	dir := filepath.Join(f.dir, ".theora", "evidence", "g1", "check-1")
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	f.write("shot.png", pixels.String())
	f.write(".theora/private.png", pixels.String())
	if err := os.WriteFile(filepath.Join(temp, "shot.png"), pixels.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	look, validate := f.e.checkLook(f.dir, dir, "http://localhost:80", temp)
	name, img, err := look(f.ctx, agent.LookRequest{Path: "shot.png"})
	if err != nil || name != "look-1.png" || !bytes.Equal(img.Data, pixels.Bytes()) {
		t.Fatalf("image copy: %s %+v %v", name, img, err)
	}
	f.write("shot.png", "changed")
	again, same, err := look(f.ctx, agent.LookRequest{Evidence: name})
	if err != nil || again != name || !bytes.Equal(same.Data, pixels.Bytes()) {
		t.Fatalf("evidence changed: %s %v", again, err)
	}
	if _, _, err := look(f.ctx, agent.LookRequest{Path: "{tmp}/shot.png"}); err != nil {
		t.Fatal(err)
	}
	if err := validate([]agent.CheckItem{{Evidence: []string{name}}}); err != nil {
		t.Fatal(err)
	}
	t.Run("refusals", func(t *testing.T) {
		for _, args := range []agent.LookRequest{
			{Path: ".theora/private.png"}, {Path: "../shot.png"}, {Path: "shot.png"}, {Evidence: "../look-1.png"}, {URL: "http://elsewhere"},
		} {
			if _, _, err := look(f.ctx, args); err == nil {
				t.Fatalf("accepted unsafe look: %+v", args)
			}
		}
		if err := validate([]agent.CheckItem{{Evidence: []string{"invented.png"}}}); err == nil {
			t.Fatal("accepted invented evidence")
		}
		if _, _, err := look(f.ctx, agent.LookRequest{URL: "http://localhost/"}); err == nil {
			t.Fatal("missing browser reported success")
		}
	})
	if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(data, pixels.Bytes()) {
		t.Fatalf("saved bytes: %v", err)
	}
}

func checkLookImages(t *testing.T) {
	t.Parallel()
	var pngData, jpegData, wideData bytes.Buffer
	for _, row := range []struct {
		out   *bytes.Buffer
		width int
	}{{&pngData, 2}, {&wideData, 2001}} {
		designOK(t, png.Encode(row.out, image.NewRGBA(image.Rect(0, 0, row.width, 2))))
	}
	designOK(t, jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil))
	for _, row := range []struct {
		name, ext, mime string
		data            []byte
		valid           bool
	}{
		{"JPEG", ".jpg", "image/jpeg", jpegData.Bytes(), true},
		{"unsupported MIME", ".webp", "image/webp", pngData.Bytes(), false},
		{"MIME mismatch", ".jpg", "image/jpeg", pngData.Bytes(), false},
		{"invalid configuration", ".png", "image/png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...), false},
		{"oversized", ".png", "image/png", append(pngData.Bytes(), make([]byte, 5*1024*1024+1-pngData.Len())...), false},
		{"dimensions", ".png", "image/png", wideData.Bytes(), false},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.write("shot"+row.ext, string(row.data))
			dir := filepath.Join(f.dir, ".theora", "evidence", "g1", "check-1")
			look, _ := f.e.checkLook(f.dir, dir, "", "")
			for i, args := range []agent.LookRequest{{Path: "shot" + row.ext}, {Image: &codex.Image{Mime: row.mime, Data: row.data}}} {
				name, img, err := look(f.ctx, args)
				if !row.valid {
					if err == nil || name != "" {
						t.Fatalf("invalid image accepted: %q %v", name, err)
					}
					continue
				}
				if err != nil || name != fmt.Sprintf("look-%d%s", i+1, row.ext) || img.Mime != row.mime || !bytes.Equal(img.Data, row.data) {
					t.Fatalf("image result: %q %s %v", name, img.Mime, err)
				}
				if _, same, err := look(f.ctx, agent.LookRequest{Evidence: name}); err != nil || !bytes.Equal(same.Data, row.data) {
					t.Fatalf("image re-read: %v", err)
				}
			}
		})
	}
}

func caseCheckServeTimeout(t *testing.T) {
	t.Parallel()
	entered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done() }))
	defer srv.Close()
	f := newCheckFixture(t, `{"run_allow":[],"timeout":"1s","serve":{"argv":["fixture"],"url":"`+srv.URL+`"}}`)
	p := &checkServer{done: make(chan struct{})}
	f.e.deps.startCheckProcess = func(context.Context, string, []string, map[string]string, io.Writer) (checkProcess, error) {
		return p, nil
	}
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.clock.advance(time.Second)
	run := finishCheck(t, f)
	var result checkResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if run.Status != "succeeded" || len(result.Items) != 1 || result.Items[0].Result != "fail" || f.provider.count("check/checker") != 0 {
		t.Fatalf("serve timeout: %+v %+v", run, result)
	}
	select {
	case <-p.done:
	default:
		t.Fatal("timed out serve was not stopped")
	}
}

func caseCheckReset(t *testing.T) {
	t.Parallel()
	t.Run("FixSelection", checkFixSelection)
	t.Run("FixPacketsAndSecondCheck", checkFixPackets)
	t.Run("FixRegistrationErrors", checkFixRegistrationErrors)
	f := newCheckFixture(t, `{"run_allow":[]}`)
	id, err := f.db.StartCheckRun(f.ctx, store.Run{StartedAt: f.clock.Now(), Stage: "check"})
	if err != nil {
		t.Fatal(err)
	}
	good, err := f.db.StartCheckRun(f.ctx, store.Run{StartedAt: f.clock.Now(), Stage: "check"})
	if err != nil {
		t.Fatal(err)
	}
	result := checkResult{Goal: "g1", Items: []agent.CheckItem{{Item: "画面", Result: "manual", Reason: "ブラウザなし", Evidence: []string{}}}}
	data, _ := json.Marshal(result)
	if err := f.db.FinishRun(f.ctx, good, "succeeded", "", string(data), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.git.AddWorktree(f.ctx, f.e.checkTree(), "", f.base); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	runs := checkRuns(t, f)
	if runs[0].ID != id || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted {
		t.Fatal(runs)
	}
	path := filepath.Join(f.e.checkEvidence("g1", good), "report.md")
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "manual") {
		t.Fatalf("report not rebuilt: %s %v", data, err)
	}
	if _, err := os.Stat(f.e.checkTree()); !os.IsNotExist(err) {
		t.Fatalf("reset retained tree: %v", err)
	}
	requireNoCheckFix(t, f)
}

func failingCheck(t *testing.T) (*fixture, store.Run, []byte) {
	f := newCheckFixture(t, `{"run_allow":[]}`, true)
	executionSQL(t, f, `UPDATE tasks SET allowed=touches WHERE goal_id='g1'`)
	clearSelection(t, f)
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	f.base = f.commit(map[string]string{"shot.png": pixels.String()})
	f.moveMain(f.base)
	f.provider.set("check/checker", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("look", agent.LookRequest{Path: "shot.png"})), nil
		}
		if n >= 2 {
			requireText(t, requestText(req), "# Original design", "착륙 뒤 앱의 Task 표", "# Previous failed items", "화면 결함")
			return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{{Item: "Task 표", Result: "fail", Reason: "다시 실패", Evidence: []string{}}}})), nil
		}
		return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{{Item: "Task 표", Result: "fail", Reason: "화면 결함", Evidence: []string{"look-1.png"}}}})), nil
	})
	f.tick()
	return f, finishCheck(t, f), pixels.Bytes()
}

func checkFixSelection(t *testing.T) {
	t.Parallel()
	f, run, _ := failingCheck(t)
	id := fmt.Sprintf("check-%d", run.ID)
	task := checkFixPaths(t, f, run.ID)
	control, err := f.db.TaskExecution(f.ctx, ref(task))
	if err != nil || !control.Selected || control.FirstRequestOrder == 0 {
		t.Fatalf("fix not selected: %+v %v", control, err)
	}
	selectExecution(t, f, "goal", "stop", id)
	before, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	after, err := f.db.ExecutionControl(f.ctx)
	if err != nil || after.Generation != before.Generation {
		t.Fatalf("reset changed generation: %+v %v", after, err)
	}
	selected, err := f.db.TaskExecution(f.ctx, ref(task))
	if err != nil || selected.Selected {
		t.Fatalf("reset changed user stop: %+v %v", after, err)
	}
}

func checkFixPaths(t *testing.T, f *fixture, run int64) graph.Task {
	id := fmt.Sprintf("check-%d", run)
	goal, err := f.db.Goal(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, goal.Spec, "docs/design/g1.md", "# Landing check", fmt.Sprint(run))
	original, err := f.db.Tasks(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	touches, allowed := graph.GoalReviewPaths(original)
	tasks, err := f.db.Tasks(f.ctx, id)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "fix" || !slices.Equal(tasks[0].Touches, touches) || !slices.Equal(tasks[0].Allowed, allowed) {
		t.Fatalf("fix paths: %+v %v", tasks, err)
	}
	return tasks[0]
}

func checkFixPackets(t *testing.T) {
	t.Parallel()
	f, run, pixels := failingCheck(t)
	id := fmt.Sprintf("check-%d", run.ID)
	for _, role := range []string{"implementer", "reviewer"} {
		spec := agent.Spec{Role: role}
		applyCheckFix(&checkFixInput{dir: f.e.checkEvidence("g1", run.ID)}, &spec)
		if _, _, err := spec.Look(f.ctx, agent.LookRequest{Evidence: "look-1.png", Image: &codex.Image{Mime: "image/png", Data: pixels}}); err == nil {
			t.Fatalf("%s evidence-only callback accepted bytes", role)
		}
		f.provider.set("fix/"+role, checkFixRole(t, role, pixels))
	}
	f.goalID = id
	f.until(func() bool { status := f.task("fix").Status; return status == graph.Done || status == graph.Blocked })
	if task := f.task("fix"); task.Status != graph.Done {
		t.Fatalf("fix did not complete: %+v\n%s", task, f.log.String())
	}
	for _, role := range []string{"implementer", "reviewer"} {
		if n := f.provider.count("fix/" + role); n != 2 {
			t.Fatalf("%s did not see evidence: %d %s", role, n, f.log.String())
		}
	}
	f.until(func() bool {
		runs := checkRuns(t, f)
		return len(runs) > 1 && runs[len(runs)-1].Status != "running"
	})
	runs := checkRuns(t, f)
	second := runs[len(runs)-1]
	if f.e.check != nil {
		second = finishCheck(t, f)
	}
	if second.Status != "succeeded" || !strings.Contains(second.Result, "다시 실패") {
		t.Fatalf("second check: %+v", second)
	}
	goals, err := f.db.Goals(f.ctx)
	if err != nil || len(goals) != 2 {
		t.Fatalf("recursive fix registered: %+v %v", goals, err)
	}
	if err := f.e.resetCheck(f.ctx); err != nil {
		t.Fatal(err)
	}
	goals, err = f.db.Goals(f.ctx)
	if err != nil || len(goals) != 2 {
		t.Fatalf("reset registered recursive fix: %+v %v", goals, err)
	}
}

func checkFixRole(t *testing.T, role string, pixels []byte) script {
	return func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			requireText(t, requestText(req), "# Landing check", "Task 표", "fail", "화면 결함", "look-1.png")
			for _, item := range req.Items {
				if len(item.Images) != 0 {
					return codex.Response{}, errors.New("evidence was preloaded")
				}
			}
			var calls []codex.Item
			for i, args := range []agent.LookRequest{{Path: "shot.png"}, {URL: "http://localhost/"}, {Evidence: "../look-1.png"}, {Evidence: "look-1.png"}} {
				call := toolCall("look", args)
				call.CallID = fmt.Sprintf("look-%d", i)
				calls = append(calls, call)
			}
			return response(calls...), nil
		}
		found, denied := false, 0
		for _, item := range req.Items {
			if strings.Contains(item.Output, "only a landing check evidence name is allowed") {
				denied++
			}
			for _, image := range item.Images {
				found = found || bytes.Equal(image.Data, pixels)
			}
		}
		if denied != 3 {
			return codex.Response{}, errors.New("evidence-only boundary did not reject path, URL and traversal")
		}
		if !found {
			return codex.Response{}, errors.New("linked evidence was not delivered")
		}
		if role == "reviewer" {
			return passReview(), nil
		}
		return writeSubmit("t1.txt", "fixed\n"), nil
	}
}

func checkFixRegistrationErrors(t *testing.T) {
	t.Parallel()
	for _, collision := range []bool{false, true} {
		t.Run(fmt.Sprint(collision), func(t *testing.T) {
			t.Parallel()
			f := newCheckFixture(t, `{"run_allow":[]}`)
			clearSelection(t, f)
			f.provider.set("check/checker", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{{Item: "表", Result: "fail", Reason: "結合失敗", Evidence: []string{}}}})), nil
			})
			// Hold registration at its write boundary; the succeeded result must survive it.
			executionSQL(t, f, `CREATE TRIGGER reject_fix BEFORE INSERT ON goals WHEN NEW.id LIKE 'check-%' BEGIN SELECT RAISE(ABORT,'hold fix'); END`)
			f.tick()
			run := finishCheck(t, f)
			id := fmt.Sprintf("check-%d", run.ID)
			executionSQL(t, f, "DROP TRIGGER reject_fix")
			if run.Status != "succeeded" {
				t.Fatal(run)
			}
			if collision {
				addExecutionGoal(t, f, id, oneTask(), nil)
			}
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			linked, err := f.db.IsCheckFix(f.ctx, id)
			if err != nil || linked == collision {
				t.Fatalf("reset registration: linked=%v collision=%v: %v", linked, collision, err)
			}
			if collision {
				tasks, err := f.db.Tasks(f.ctx, id)
				if err != nil || len(tasks) != 1 || tasks[0].ID != "t1" {
					t.Fatalf("unrelated Goal changed: %+v %v", tasks, err)
				}
			}
		})
	}
}
