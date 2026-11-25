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
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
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
		testCase := func(t *testing.T) {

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
		}
		t.Run(map[bool]string{false: "merge", true: "goal-review"}[review], func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func caseCheckRequestConditions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                        string
		design, definition, checker bool
	}{
		{name: "no definition", design: true, checker: true},
		{name: "no design", definition: true, checker: true},
		{name: "checker off", design: true, definition: true},
	} {
		testCase := func(t *testing.T) {

			f := landingFixture(t, false, tc.design, tc.definition, tc.checker)
			f.done()
			requireText(t, f.log.String(), "landing check: none g1")
			if got := landingRequests(t, f); len(got) != 0 {
				t.Fatalf("request conditions: %+v", got)
			}
			checkLandingPending(t, f, 0)
		}
		t.Run(tc.name, func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func caseCheckAlreadyDone(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleCaseCheckAlreadyDone) }

func bubbleCaseCheckAlreadyDone(t *testing.T) {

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
		testCase := func(t *testing.T) {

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
		}
		t.Run(source, func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func caseCheckDefinitionAtMergedHead(t *testing.T) {
	t.Parallel()
	for _, committed := range []bool{false, true} {
		testCase := func(t *testing.T) {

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
		}
		t.Run(map[bool]string{false: "checkout only", true: "added by Task"}[committed], func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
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
	server *memoryServer
}

func (s *checkServer) Done() <-chan struct{} { return s.done }
func (s *checkServer) Stop() error {
	s.once.Do(func() {
		if s.server != nil {
			_ = s.server.Close()
		}
		close(s.done)
	})
	return nil
}

func caseCheckRunEvidence(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleCaseCheckRunEvidence) }

func bubbleCaseCheckRunEvidence(t *testing.T) {

	f := newCheckFixture(t, `{"run_allow":[["fixture"]],"serve":{"argv":["fixture","{port}"],"url":"http://127.0.0.1:{port}"}}`)
	ready, entered, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	process := &checkServer{done: make(chan struct{})}
	t.Cleanup(func() { _ = process.Stop() })
	f.e.deps.startCheckProcess = func(ctx context.Context, tree string, argv []string, _ map[string]string, out io.Writer) (checkProcess, error) {
		if tree != f.e.checkTree() || strings.Contains(argv[1], "{port}") {
			return nil, errors.New("wrong serve inputs")
		}
		var err error
		process.server, err = f.network.serve("127.0.0.1:"+argv[1], http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			once.Do(func() { close(ready) })
			w.WriteHeader(http.StatusOK)
		}))
		if err != nil {
			return nil, err
		}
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
	if run.Status != "succeeded" || runUsage(t, f, run.ID).Input == 0 {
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
}

func caseCheckAppStart(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, definition string }{
		{"unknown", `{"run_allow":[],"typo":true}`},
		{"empty argv", `{"run_allow":[[]]}`},
		{"early exit", `{"run_allow":[],"serve":{"argv":["fixture"],"url":"http://127.0.0.1:{port}"}}`},
	} {
		testCase := func(t *testing.T) {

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
		}
		t.Run(row.name, func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func caseCheckRunFailures(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"failed", "interrupted", "auth"} {
		testCase := func(t *testing.T) {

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
		}
		t.Run(kind, func(t *testing.T) { t.Parallel(); synctest.Test(t, testCase) })
	}
}

func caseCheckLookAccess(t *testing.T) {
	t.Parallel()
	t.Run("images", checkLookImages)
	for _, name := range []string{"paths", "refusals"} {
		t.Run(name, fixtureBubble(func(t *testing.T) { checkLookAccessPaths(t, name == "refusals") }))
	}
}

func checkLookAccessPaths(t *testing.T, refusals bool) {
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
	if refusals {
		checkLookAccessRefusals(t, f.ctx, look, validate)
	}
	if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(data, pixels.Bytes()) {
		t.Fatalf("saved bytes: %v", err)
	}
}

// refusals leaf가 자기 fixture에서 준비한 경로·증거 상태로 거부 경계를 검사한다.
func checkLookAccessRefusals(t *testing.T, ctx context.Context, look func(context.Context, agent.LookRequest) (string, codex.Image, error), validate func([]agent.CheckItem) error) {
	for _, args := range []agent.LookRequest{
		{Path: ".theora/private.png"}, {Path: "../shot.png"}, {Path: "shot.png"}, {Evidence: "../look-1.png"}, {URL: "http://elsewhere"},
	} {
		if _, _, err := look(ctx, args); err == nil {
			t.Fatalf("accepted unsafe look: %+v", args)
		}
	}
	if err := validate([]agent.CheckItem{{Evidence: []string{"invented.png"}}}); err == nil {
		t.Fatal("accepted invented evidence")
	}
	if _, _, err := look(ctx, agent.LookRequest{URL: "http://localhost/"}); err == nil {
		t.Fatal("missing browser reported success")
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
		testCase := func(t *testing.T) {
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
		}
		t.Run(row.name, func(t *testing.T) { synctest.Test(t, testCase) })
	}
}

func caseCheckServeTimeout(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleCaseCheckServeTimeout) }

func bubbleCaseCheckServeTimeout(t *testing.T) {
	f := newCheckFixture(t, `{"run_allow":[]}`)
	entered := make(chan struct{})
	srv := f.network.server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done() }))
	f.base = f.commit(map[string]string{"theora.check.json": `{"run_allow":[],"timeout":"1s","serve":{"argv":["fixture"],"url":"` + srv.URL + `"}}`})
	f.moveMain(f.base)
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

func caseCheckReset(t *testing.T) { t.Parallel(); synctest.Test(t, bubbleCaseCheckReset) }

func bubbleCaseCheckReset(t *testing.T) {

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
	if err := f.db.FinishRun(f.ctx, good, "succeeded", "", string(data), f.clock.Now()); err != nil {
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
}

func caseCheckStop(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"serve-wait", "checker", "pending"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {
			checkLandingStopCase(t, mode)
		}))
	}
}

func checkLandingStopCase(t *testing.T, mode string) {
	f := newCheckFixture(t, `{"run_allow":[]}`)
	if mode == "pending" {
		stopDoneGoal(t, f, "g1")
		f.tick()
		if f.e.check != nil || len(checkRuns(t, f)) != 0 {
			t.Fatalf("stopped pending check started: %+v", checkRuns(t, f))
		}
		checkLandingPending(t, f, 0)
		return
	}
	entered := make(chan struct{})
	p := &checkServer{done: make(chan struct{})}
	t.Cleanup(func() { _ = p.Stop() })
	if mode == "serve-wait" {
		srv := f.network.server(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			closeOnce(entered)
			<-r.Context().Done()
		}))
		f.base = f.commit(map[string]string{"theora.check.json": `{"run_allow":[],"serve":{"argv":["fixture","--port","{port}"],"url":"` + srv.URL + `"}}`})
		f.moveMain(f.base)
		f.e.deps.startCheckProcess = func(_ context.Context, _ string, _ []string, _ map[string]string, out io.Writer) (checkProcess, error) {
			_, err := io.WriteString(out, strings.Repeat("earlier ", 300)+"\nwaiting for port")
			return p, err
		}
	} else {
		f.provider.set("check/checker", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			closeOnce(entered)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
	}
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	if mode == "serve-wait" {
		f.clock.advance(7 * time.Second)
	}
	stopDoneGoal(t, f, "g1")
	f.tick()
	run := finishCheck(t, f)
	assertStoppedCheckRun(t, f, run, mode, p)
}

func stopDoneGoal(t *testing.T, f *fixture, goal string) {
	t.Helper()
	control, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: "goal", Action: "stop", Target: goal, ExpectedGeneration: control.Generation}); err != nil {
		t.Fatalf("stop done goal with landing check: %v", err)
	}
}

func assertStoppedCheckRun(t *testing.T, f *fixture, run store.Run, mode string, p *checkServer) {
	t.Helper()
	if run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatalf("stopped check run = %+v, want interrupted", run)
	}
	assertStoppedCheckDetails(t, run, mode, p)
	if _, err := os.Stat(filepath.Join(f.e.checkEvidence("g1", run.ID), "report.md")); !os.IsNotExist(err) {
		t.Fatalf("stopped check wrote report: %v", err)
	}
	checkLandingPending(t, f, 0)
	f.tick()
	if f.e.check != nil || len(checkRuns(t, f)) != 1 {
		t.Fatalf("cancelled landing check restarted: %+v", checkRuns(t, f))
	}
	control, err := f.db.ExecutionControl(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.SelectExecution(f.ctx, store.ExecutionRequest{Scope: "goal", Action: "stop", Target: "g1", ExpectedGeneration: control.Generation}); !errors.Is(err, store.ErrExecutionTargetEnded) {
		t.Fatalf("second stop after cancel = %v, want ErrExecutionTargetEnded", err)
	}
}

func assertStoppedCheckDetails(t *testing.T, run store.Run, mode string, p *checkServer) {
	t.Helper()
	var result struct {
		checkResult
		Stopped *checkServeStopped `json:"stopped"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatalf("decode stopped check result %q: %v", run.Result, err)
	}
	if mode != "serve-wait" {
		if result.Stopped != nil {
			t.Fatalf("checker stop recorded serve details: %+v", result.Stopped)
		}
		return
	}
	select {
	case <-p.done:
	default:
		t.Fatal("stopped serve process was not stopped")
	}
	s := result.Stopped
	if s == nil || len(s.Argv) != 3 || s.Argv[0] != "fixture" || s.Elapsed != "7s" {
		t.Fatalf("serve stop details = %+v", s)
	}
	if !strings.Contains(s.LogTail, "waiting for port") || len([]rune(s.LogTail)) > 490 {
		t.Fatalf("serve stop log tail = %q", s.LogTail)
	}
}
