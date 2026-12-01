package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestWikiRun(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"request-merge", wikiRequestMerge},
		{"request-goal-review", wikiRequestReview},
		{"admission", wikiAdmission},
		{"build-and-update", wikiPackets},
		{"retry-validation", wikiValidation},
		{"failure-limit", wikiFailures},
		{"batch", wikiBatch},
		{"packet-limits", wikiPacketLimits},
		{"dropped", wikiDropped},
		{"worker-lifetime", wikiWorkerLifetime},
		{"reset-open", wikiResetOpen},
		{"repeat-idle", wikiRepeatIdle},
		{"checkout", wikiCheckout},
		{"git-symlink-checkout", wikiSymlink},
	} {
		t.Run(row.name, row.run)
	}
}

// Git publication semantics have their own contract; this boundary records the run's submitted input.
type wikiRunGit struct {
	Git
	mu        sync.Mutex
	processed map[string]bool
	lastBase  string
	base      string
	goals     []string
	committed map[string]gitops.WikiFile
}

func (g *wikiRunGit) WikiHistory(context.Context, string) (map[string]bool, string, error) {
	return g.processed, g.lastBase, nil
}

func (g *wikiRunGit) WikiWorktree(_ context.Context, tree string) (map[string]gitops.WikiFile, error) {
	files, err := fakeReadTree(tree)
	result := map[string]gitops.WikiFile{}
	for name, data := range files {
		if strings.HasPrefix(name, "docs/wiki/") {
			result[name] = gitops.WikiFile{Kind: "file", Data: data}
		}
	}
	return result, err
}

func (g *wikiRunGit) CommitWiki(ctx context.Context, tree, base string, _ int64, goals []string) (string, error) {
	files, err := g.WikiWorktree(ctx, tree)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.base, g.goals, g.committed = base, append([]string(nil), goals...), files
	return strings.Repeat("a", 40), err
}

func wikiNew(t *testing.T, files map[string]string) (*fixture, *wikiRunGit) {
	f := newFixture(t, oneTask(), nil)
	if len(files) != 0 {
		f.base = f.commit(files)
		f.moveMain(f.base)
	}
	f.done()
	f.waitJobs()
	g := &wikiRunGit{Git: f.git, processed: map[string]bool{}}
	f.write(".theora/roles/librarian/agent.md", strings.Repeat("Document current repository knowledge and reasons. ", 180))
	f.deps.Git = g
	f.deps.Roles.Librarian = Role{Provider: "codex", Model: "librarian", ContextTokens: 166667}
	f.e = New(f.deps)
	return f, g
}

func wikiRuns(t *testing.T, f *fixture) []store.Run {
	runs, err := f.db.Runs(f.waitCtx, graph.TaskRef{GoalID: store.WikiGoal, ID: store.WikiTask}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func wikiFinish(t *testing.T, f *fixture) store.Run {
	if f.e.wiki == nil {
		t.Fatal("wiki job did not start")
	}
	if err := waitBackground(f.waitCtx, f.e.wiki); err != nil {
		t.Fatal(err)
	}
	if err := collectBackground(&f.e.wiki); err != nil {
		t.Fatal(err)
	}
	runs := wikiRuns(t, f)
	return runs[len(runs)-1]
}

func wikiNotes(t *testing.T, f *fixture, run int64) map[string]json.RawMessage {
	events, err := f.db.Events(f.waitCtx, run)
	if err != nil {
		t.Fatal(err)
	}
	notes := map[string]json.RawMessage{}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var next map[string]json.RawMessage
		if err := json.Unmarshal([]byte(event.Payload), &next); err != nil {
			t.Fatal(err)
		}
		for key, value := range next {
			notes[key] = value
		}
	}
	return notes
}

func wikiRequestMerge(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiRequestMerge) }

func bubblewikiRequestMerge(t *testing.T) { wikiRequest(t, false) }
func wikiRequestReview(t *testing.T)      { t.Parallel(); synctest.Test(t, bubblewikiRequestReview) }

func bubblewikiRequestReview(t *testing.T) { wikiRequest(t, true) }

func wikiState(t *testing.T, f *fixture) (request, failures int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRowContext(f.waitCtx, `SELECT wiki_request,wiki_failures FROM goals WHERE id='G-1'`).Scan(&request, &failures); err != nil {
		t.Fatal(err)
	}
	return request, failures
}

func wikiRequest(t *testing.T, review bool) {

	tasks := oneTask()
	last, stage := "T-1", "merge"
	if review {
		tasks = append(tasks, graph.Task{ID: "T-2", Touches: []string{"t2.txt"}})
		last, stage = "T-3", "goal_review"
	}
	f := newFixture(t, tasks, nil)
	executionSQL(t, f, `CREATE TRIGGER hold_wiki_done BEFORE UPDATE OF status ON tasks
		WHEN NEW.id='`+last+`' AND NEW.status='done'
		BEGIN SELECT RAISE(ABORT,'hold wiki completion'); END`)
	waitLandingError(t, f, "hold wiki completion")
	run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "G-1", ID: last}, stage)
	if err != nil {
		t.Fatal(err)
	}
	request, failures := wikiState(t, f)
	if request <= 0 || failures != 0 {
		t.Fatalf("Goal completion lost wiki request: %d, failures=%d", request, failures)
	}
	f.waitJobs()
	executionSQL(t, f, "DROP TRIGGER hold_wiki_done")
	f.e = New(f.deps)
	f.done()
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(event.Payload, `"wiki_request"`) {
			t.Fatalf("wiki request was written as an event: %+v", event)
		}
	}
	if got, failures := wikiState(t, f); got != request || failures != 0 {
		t.Fatalf("wiki request changed after completion retry: %d, failures=%d; want %d", got, failures, request)
	}
	pending, err := f.db.PendingWiki(f.ctx)
	if err != nil || !reflect.DeepEqual(pending, []string{"G-1"}) {
		t.Fatalf("completed goal request missing: %v %v", pending, err)
	}
}

func wikiSubmitPage(body string) codex.Response {
	return response(toolCall("write_file", map[string]any{"path": "docs/wiki/index.md", "content": body}), toolCall("submit_wiki", map[string]any{"summary": "Document project"}))
}

const wikiIndex = "---\ndescription: Project knowledge\n---\nProject index.\n"

func wikiAdmission(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"role-off", "no-request", "processed", "publishing"} {
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {

			f, g := wikiNew(t, nil)
			role := f.deps.Roles.Librarian
			switch name {
			case "role-off":
				f.deps.Roles.Librarian = Role{}
			case "no-request":
				executionSQL(t, f, `UPDATE goals SET wiki_request=0`)
			case "processed":
				g.processed["G-1"] = true
			case "publishing":
				f.provider.set("wiki/librarian", func(context.Context, codex.Request, int) (codex.Response, error) {
					return wikiSubmitPage(wikiIndex), nil
				})
				f.tick()
				if run := wikiFinish(t, f); run.Status != "succeeded" {
					t.Fatal(run)
				}
			}
			f.e = New(f.deps)
			before := len(wikiRuns(t, f))
			f.tick()
			if name == "publishing" {
				wikiFinish(t, f)
			}
			if f.e.wiki != nil || len(wikiRuns(t, f)) != before {
				t.Fatalf("inadmissible wiki run started: %s", name)
			}
			if name == "role-off" {
				f.e.deps.Roles.Librarian = role
				f.provider.set("wiki/librarian", func(context.Context, codex.Request, int) (codex.Response, error) {
					return wikiSubmitPage(wikiIndex), nil
				})
				f.tick()
				if run := wikiFinish(t, f); run.Status != "succeeded" {
					t.Fatal("시작 가능 여부 변경이 idle 판정을 무효화하지 않음", run)
				}
			}
		}))
	}
}

func wikiPackets(t *testing.T) {
	t.Parallel()
	for _, update := range []bool{false, true} {
		t.Run(map[bool]string{false: "build", true: "update"}[update], parallelFixtureBubble(func(t *testing.T) {

			files := map[string]string{}
			if update {
				files["docs/wiki/index.md"] = wikiIndex
				files["docs/wiki/topic.md"] = "---\ndescription: Topic\n---\n[[missing-page]]\n`docs/deleted.md`\n"
				files["docs/wiki/human/Topic.md"] = "Human page"
			}
			f, g := wikiNew(t, files)
			g.lastBase = f.base
			f.write(".theora/lessons/G-1.pairs.md", "Original review and correction pair.")
			f.provider.set("wiki/librarian", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				runs := wikiRuns(t, f)
				if string(wikiNotes(t, f, runs[len(runs)-1].ID)["wiki_goals"]) != `["G-1"]` {
					t.Error("goals were not recorded before the librarian request")
				}
				packet := requestText(req)
				requireText(t, packet, "G-1", "Fixture", f.task("T-1").MergedCommit, "Original review and correction pair.", "- t1.txt")
				if update {
					requireText(t, packet, "모드: 갱신", "docs/wiki/topic.md", "duplicate", "missing-page", "Project index.", `docs/wiki/topic.md: missing repository path "docs/deleted.md"`)
				} else {
					requireText(t, packet, "모드: 구축")
				}
				return wikiSubmitPage(wikiIndex), nil
			})
			f.tick()
			run := wikiFinish(t, f)
			if run.Status != "succeeded" || run.Stage != "wiki" || runUsage(t, f, run.ID).Input == 0 || run.BaseCommit != f.head() {
				t.Fatalf("wiki run failed: %+v", run)
			}
			notes := wikiNotes(t, f, run.ID)
			if string(notes["wiki_goals"]) != `["G-1"]` || string(notes["wiki_commit"]) != `"`+strings.Repeat("a", 40)+`"` {
				t.Fatalf("wiki success notes: %+v", notes)
			}
			g.mu.Lock()
			defer g.mu.Unlock()
			if g.base != run.BaseCommit || !reflect.DeepEqual(g.goals, []string{"G-1"}) || string(g.committed["docs/wiki/index.md"].Data) != wikiIndex {
				t.Fatalf("wrong commit inputs: %s %v %+v", g.base, g.goals, g.committed)
			}
			if _, err := os.Stat(filepath.Join(f.dir, ".theora", "worktrees", "wiki")); !os.IsNotExist(err) {
				t.Fatalf("wiki worktree not removed: %v", err)
			}
		}))
	}
}

func wikiValidation(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiValidation) }

func bubblewikiValidation(t *testing.T) {

	f, _ := wikiNew(t, map[string]string{"docs/source.md": "Source document"})
	f.provider.set("wiki/librarian", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return wikiSubmitPage("missing frontmatter"), nil
		}
		var output strings.Builder
		for _, item := range req.Items {
			output.WriteString(item.Output)
		}
		if n == 1 {
			requireText(t, output.String(), "tool_error", "description")
			return wikiSubmitPage(wikiIndex + "`docs/missing.md`\n"), nil
		}
		requireText(t, output.String(), "tool_error", `docs/wiki/index.md: missing repository path "docs/missing.md"`)
		return wikiSubmitPage(wikiIndex + "`docs/source.md`\n"), nil
	})
	f.tick()
	run := wikiFinish(t, f)
	if run.Status != "succeeded" || f.provider.count("wiki/librarian") != 3 || len(wikiRuns(t, f)) != 1 {
		t.Fatalf("validation rejection did not retry in same run: %+v", run)
	}
}

func wikiBatch(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiBatch) }

func bubblewikiBatch(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	firstDesign := "# 첫 Goal 설계\n" + strings.Repeat("설", 61000) + "\nFIRST_DESIGN_END"
	secondDesign := "# 둘째 Goal 설계\n별도 결과와 이유\nSECOND_DESIGN_END"
	updateDesign(t, f, firstDesign)
	f.done()
	f.waitJobs()
	g := &wikiRunGit{Git: f.git, processed: map[string]bool{}}
	f.deps.Git = g
	f.write(".theora/roles/librarian/agent.md", strings.Repeat("Document current repository knowledge and reasons. ", 180))
	f.goalID = "G-2"
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "G-2", Title: "Second goal", Spec: "More knowledge", Design: secondDesign}, []graph.Task{{GoalID: "G-2", ID: "T-2", Title: "Other task", Spec: "Implement other", Status: graph.Pending, Touches: []string{"t2.txt"}}}, nil); err != nil {
		t.Fatal(err)
	}
	f.done()
	f.waitJobs()
	f.deps.Roles.Librarian = Role{Provider: "codex", Model: "librarian", ContextTokens: 166667}
	f.e = New(f.deps)
	f.write(".theora/lessons/G-1.pairs.md", strings.Repeat("가", 7000))
	f.write(".theora/lessons/G-2.pairs.md", strings.Repeat("나", 7000)+"LESSON_END")
	f.provider.set("wiki/librarian", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := requestText(req)
		requireText(t, packet, "Goal G-1", "Goal G-2", "Second goal", f.task("T-2").MergedCommit)
		_, goalSections, _ := strings.Cut(packet, "\n## Goal G-1 — ")
		first, second, _ := strings.Cut(goalSections, "\n## Goal G-2 — ")
		if !strings.Contains(first, "\n설계:\n"+firstDesign+"\n\n교훈:") || !strings.Contains(second, "\n설계:\n"+secondDesign+"\n\n교훈:") {
			t.Error("each Goal section must contain its entire card design, including its last sentence")
		}
		if strings.Count(packet, "가") != 7000 || strings.Count(packet, "나") != 5000 || strings.Contains(packet, "LESSON_END") {
			t.Error("combined lessons were not capped at 12000 runes")
		}
		return wikiSubmitPage(wikiIndex), nil
	})
	f.tick()
	run := wikiFinish(t, f)
	if run.Status != "succeeded" || string(wikiNotes(t, f, run.ID)["wiki_goals"]) != `["G-1","G-2"]` || len(wikiRuns(t, f)) != 1 {
		t.Fatalf("requests were not batched: %+v", run)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !reflect.DeepEqual(g.goals, []string{"G-1", "G-2"}) {
		t.Fatalf("commit lost batched goals: %v", g.goals)
	}
}

func wikiDropped(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiDropped) }

func bubblewikiDropped(t *testing.T) {

	f, _ := wikiNew(t, nil)
	f.provider.set("wiki/librarian", func(context.Context, codex.Request, int) (codex.Response, error) {
		return wikiSubmitPage(wikiIndex), nil
	})
	f.tick()
	first := wikiFinish(t, f)
	if first.Status != "succeeded" {
		t.Fatal(first)
	}
	if err := f.db.AppendEvent(f.ctx, first.ID, "note", `{"wiki_dropped":true}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	f.tick()
	second := wikiFinish(t, f)
	if second.Status != "succeeded" || second.ID == first.ID || string(wikiNotes(t, f, second.ID)["wiki_goals"]) != `["G-1"]` {
		t.Fatalf("dropped success did not return its goals to a new run: %+v", second)
	}
}

func wikiPacketLimits(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiPacketLimits) }

func bubblewikiPacketLimits(t *testing.T) {

	f, g := wikiNew(t, map[string]string{"docs/wiki/index.md": wikiIndex, "docs/wiki/human/keep.md": "Before"})
	g.lastBase = f.head()
	files := map[string]string{"docs/wiki/human/keep.md": "After"}
	for i := 0; i < 401; i++ {
		files[fmt.Sprintf("changed/%03d.txt", i)] = "Changed"
	}
	f.moveMain(f.commit(files))
	f.provider.set("wiki/librarian", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := requestText(req)
		requireText(t, packet, "changed/000.txt", "changed/399.txt", "401", "400")
		if strings.Contains(packet, "changed/400.txt") || strings.Contains(packet, "docs/wiki/human/keep.md") || strings.Contains(packet, "- t1.txt") {
			t.Error("changed paths did not respect the previous Wiki-Base, wiki exclusion and 400-path cap")
		}
		return wikiSubmitPage(wikiIndex), nil
	})
	f.tick()
	if run := wikiFinish(t, f); run.Status != "succeeded" {
		t.Fatal(run)
	}
}

func wikiWorkerLifetime(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiWorkerLifetime) }

func bubblewikiWorkerLifetime(t *testing.T) {

	f, _ := wikiNew(t, nil)
	entered := make(chan struct{})
	f.provider.set("wiki/librarian", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	f.tick()
	runs := wikiRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "running" {
		t.Fatalf("running librarian was duplicated: %+v", runs)
	}
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	waiting := f.e.waitingRuns()
	f.e.UnlockSwitch()
	if err != nil || safe || !reflect.DeepEqual(waiting, []int64{runs[0].ID}) {
		t.Fatalf("switch ignored librarian: safe=%t waiting=%v err=%v", safe, waiting, err)
	}
	if err := f.e.Leave(f.waitCtx); err != nil {
		t.Fatal(err)
	}
	if run := wikiRuns(t, f)[0]; run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatalf("leave did not join and close wiki run: %+v", run)
	}
	if _, err := os.Stat(f.e.wikiTree()); !os.IsNotExist(err) {
		t.Fatalf("leave did not remove wiki worktree: %v", err)
	}
}

func wikiResetOpen(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiResetOpen) }

func wikiRepeatIdle(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiRepeatIdle) }

// Bare fake Git: the wrapper's WikiHistory hides the calls this row measures.
func bubblewikiRepeatIdle(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.done()
	f.waitJobs()
	f.write(".theora/roles/librarian/agent.md", strings.Repeat("Document current repository knowledge and reasons. ", 180))
	f.deps.Roles.Librarian = Role{Provider: "codex", Model: "librarian", ContextTokens: 166667}
	executionSQL(t, f, `UPDATE goals SET wiki_failures=1 WHERE id='G-1'`)
	f.provider.set("wiki/librarian", func(context.Context, codex.Request, int) (codex.Response, error) {
		return wikiSubmitPage(wikiIndex), nil
	})
	f.e = New(f.deps)
	f.tick()
	if run := wikiFinish(t, f); run.Status != "succeeded" {
		t.Fatal(run)
	}
	f.tick()
	wikiFinish(t, f)
	if published := wikiPublishMain(t, f); published == f.base {
		t.Fatal("wiki publication did not advance main")
	}
	// One tick consumes the published request and records the settled head.
	f.tick()
	if request, failures := wikiState(t, f); request != 0 || failures != 0 {
		t.Fatalf("published request was not consumed: request=%d failures=%d", request, failures)
	}
	history, releases := len(f.calls("WikiHistory")), len(f.calls("ReleaseWiki"))
	if history == 0 || releases == 0 {
		t.Fatalf("published head was not judged: history=%d releases=%d", history, releases)
	}
	f.tick()
	if len(f.calls("WikiHistory")) != history || len(f.calls("ReleaseWiki")) != releases {
		t.Fatalf("unchanged head repeated the wiki judgment: history %d->%d, releases %d->%d",
			history, len(f.calls("WikiHistory")), releases, len(f.calls("ReleaseWiki")))
	}
	// A moved head invalidates the single verdict; the same head afterwards does not.
	moved := f.commit(map[string]string{"outside.txt": "Main advanced\n"})
	f.moveMain(moved)
	f.tick()
	if calls := f.calls("WikiHistory"); len(calls) != history+1 || !strings.Contains(calls[len(calls)-1], moved) {
		t.Fatalf("moved head did not reach the judgment: %v", calls[history:])
	}
	f.tick()
	if calls := f.calls("WikiHistory"); len(calls) != history+1 {
		t.Fatalf("the moved head was judged again without another move: %v", calls[history+1:])
	}
}

func bubblewikiResetOpen(t *testing.T) {

	f, _ := wikiNew(t, nil)
	id, err := f.db.StartWikiRun(f.ctx, store.Run{StartedAt: f.clock.Now(), Worktree: f.e.wikiTree(), BaseCommit: f.head()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AppendEvent(f.ctx, id, "note", `{"wiki_goals":["G-1"]}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.git.AddWorktree(f.ctx, f.e.wikiTree(), "", f.head()); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if run := wikiRuns(t, f)[0]; run.Status != "interrupted" || run.Failure != graph.Interrupted {
		t.Fatalf("reset left wiki run open: %+v", run)
	}
	if _, err := os.Stat(f.e.wikiTree()); !os.IsNotExist(err) {
		t.Fatalf("reset left wiki worktree: %v", err)
	}
}

func wikiFailures(t *testing.T) {
	t.Parallel()
	for _, interrupted := range []bool{false, true} {
		t.Run(map[bool]string{false: "failed", true: "interrupted"}[interrupted], parallelFixtureBubble(func(t *testing.T) {

			f, _ := wikiNew(t, nil)
			entered := make(chan struct{}, 1)
			f.provider.set("wiki/librarian", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
				if interrupted && n == 0 {
					entered <- struct{}{}
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
				return codex.Response{}, errors.New("librarian unavailable")
			})
			f.tick()
			if interrupted {
				awaitSignal(t, f.waitCtx, entered)
				f.e.wiki.cancel()
			}
			first := wikiFinish(t, f)
			if interrupted && first.Failure != graph.Interrupted {
				t.Fatal(first)
			}
			wantFailures := 1
			if interrupted {
				wantFailures = 0
			}
			if request, failures := wikiState(t, f); request <= 0 || failures != wantFailures {
				t.Fatalf("wrong first failure state: request=%d failures=%d; want %d", request, failures, wantFailures)
			}
			f.tick()
			wikiFinish(t, f)
			if interrupted {
				f.tick()
				wikiFinish(t, f)
			}
			f.tick()
			want := 2
			if interrupted {
				want = 3
			}
			if runs := wikiRuns(t, f); len(runs) != want || f.e.wiki != nil {
				t.Fatalf("two failures did not exhaust request: %+v", runs)
			}
			if request, failures := wikiState(t, f); request <= 0 || failures != 2 {
				t.Fatalf("wrong exhausted request: request=%d failures=%d", request, failures)
			}
		}))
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
