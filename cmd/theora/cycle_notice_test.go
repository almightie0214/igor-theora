package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestCycleNotice(t *testing.T) {
	testHome(t)
	t.Run("history and languages", checkCycleNoticeHistory)
	t.Run("project isolation and dismiss", checkCycleNoticeSources)
	t.Run("journal retry and delivery", checkCycleNoticeWatch)
	runConsoleBrowser(t, consoleReadRoot, "console_cycle_notice_test.mjs")
}

func writeCycleFixture(t *testing.T, project string, s *store.Store, attempt int) store.ModelTurn {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	compareSQL(t, compareDB(t, project), `UPDATE tasks SET status='running',attempt=?,execution_selected=1,command_generation=1 WHERE goal_id='g' AND id='t'`, attempt)
	id, err := s.StartRun(t.Context(), store.Run{GoalID: "g", TaskID: "t", Attempt: attempt, Round: 1, Stage: "capture", StartedAt: at})
	designOK(t, err)
	designOK(t, s.FinishRun(t.Context(), id, "failed", graph.EmptyCandidate, `{}`, at))
	plan := store.ModelTurn{SourceRun: id, Attempt: attempt + 1, DecisionSeq: 17, Generation: 1,
		Chain: json.RawMessage(`[{"Provider":"codex","Model":"m"}]`), Cycle: true}
	tx, err := compareDB(t, project).BeginTx(t.Context(), nil)
	designOK(t, err)
	defer tx.Rollback()
	designOK(t, store.RecordModelTurnTx(t.Context(), tx, graph.TaskRef{GoalID: "g", ID: "t"}, plan, at))
	designOK(t, tx.Commit())
	return plan
}

func checkCycleNoticeHistory(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal("unapplied plans must not be inferred", rows)
	}
	plan := writeCycleFixture(t, dir, s, 1)
	first := consoleInboxOf(t, s, dir)
	if len(first) != 1 || first[0]["kind"] != "model_cycle" || first[0]["run"] != float64(plan.SourceRun) || first[0]["task"] != "t" {
		t.Fatal("missing source-bound first notice", first)
	}
	cycles, err := s.ModelCycleNotices(t.Context())
	designOK(t, err)
	key := cycles[0].Key
	if first[0]["key"] != key || first[0]["at"] != "2026-01-02T03:04:05Z" {
		t.Fatal(first)
	}
	p := checkCycleNoticeLanguages(t, home, dir, s, key, plan.SourceRun)
	checkCycleNoticeCompletion(t, dir, s, p, key)
	task, err := s.Task(t.Context(), ref)
	if err != nil || task.Status != graph.Done {
		t.Fatal(task, err)
	}
}

func checkCycleNoticeLanguages(t *testing.T, home, dir string, s *store.Store, key string, run int64) *pushStore {
	p := newPushStore(t.TempDir())
	source := consoleProjectSources(dir).Sources[0]
	task, err := s.Task(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	var stored pushNotice
	for _, language := range lang.Languages() {
		designOK(t, lang.Save(home, language.Code))
		rows := consoleInboxOf(t, s, dir)
		text := lang.Text(language.Code, "구현 모델을 처음으로 한 바퀴 돌았습니다. 새 대화로 작업을 이어 갔습니다.")
		if len(rows) != 1 || rows[0]["key"] != key || rows[0]["text"] != text {
			t.Fatal(language.Code, rows)
		}
		if language.Code != "ko" && text == "구현 모델을 처음으로 한 바퀴 돌았습니다. 새 대화로 작업을 이어 갔습니다." {
			t.Fatal("missing cycle translation", language.Code)
		}
		notices, err := pushProjectNotices(t.Context(), s, source)
		designOK(t, err)
		want := pushNotice{Key: key, Project: source.ID, Title: lang.Text(language.Code, "모델 첫 순환"),
			Body: fmt.Sprintf("T-%d | %s · %s", task.Seq, task.Title, text), URL: fmt.Sprintf("/task/g/t?source=%s&run=%d", source.ID, run)}
		if !reflect.DeepEqual(notices, []pushNotice{want}) {
			t.Fatal("wrong cycle content or Task log link", notices, want)
		}
		if stored.Key == "" {
			stored = notices[0]
			stored.Seq = 1
		}
		designOK(t, p.recordNotices(notices, false))
		p = newPushStore(p.home)
		d, err := p.data()
		if err != nil || !reflect.DeepEqual(d.Journal, []pushNotice{stored}) {
			t.Fatal("language/restart rewrote journal", d, err)
		}
	}
	return p
}

func checkCycleNoticeCompletion(t *testing.T, dir string, s *store.Store, p *pushStore, key string) {
	writeCycleFixture(t, dir, s, 2)
	compareSQL(t, compareDB(t, dir), `UPDATE tasks SET title='renamed',status='done' WHERE goal_id='g' AND id='t'`)
	rows := consoleInboxOf(t, s, dir)
	if len(rows) != 1 || rows[0]["key"] != key || rows[0]["task_title"] != "renamed" {
		t.Fatal("later cycle or completion changed event", rows)
	}
	read, err := store.OpenReadOnly(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer read.Close()
	notices, err := pushProjectNotices(t.Context(), read, consoleProjectSources(dir).Sources[0])
	designOK(t, err)
	designOK(t, p.recordNotices(notices, false))
	d, err := p.data()
	if err != nil || len(d.Journal) != 1 {
		t.Fatal("second cycle created push", d, err)
	}
}

func checkCycleNoticeSources(t *testing.T) {
	projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	for i, s := range []*store.Store{sa, sb} {
		seedTask(t, s)
		writeCycleFixture(t, []string{a, b}[i], s, 1)
	}
	rowsA, rowsB := consoleInboxOf(t, sa, a), consoleInboxOf(t, sb, b)
	if len(rowsA) != 1 || len(rowsB) != 1 || rowsA[0]["key"] != rowsB[0]["key"] {
		t.Fatal("expected colliding source events", rowsA, rowsB)
	}
	p := newPushStore(t.TempDir())
	for i, s := range []*store.Store{sa, sb} {
		notices, err := pushProjectNotices(t.Context(), s, consoleProjectSource{ID: []string{"a", "b"}[i]})
		designOK(t, err)
		designOK(t, p.recordNotices(notices, false))
	}
	before, err := sb.Task(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	dismissConsoleKeys(t, designFresh(b, sb), rowsB[0]["key"].(string))
	after, err := sb.Task(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || !reflect.DeepEqual(before, after) || len(consoleInboxOf(t, sb, b)) != 0 || len(consoleInboxOf(t, sa, a)) != 1 {
		t.Fatal("dismiss crossed source or changed Task", before, after, err)
	}
	d, err := p.data()
	if err != nil || len(d.Journal) != 2 || d.Journal[0].Project == d.Journal[1].Project || d.Journal[0].Target != "" || d.Journal[1].Target != "" {
		t.Fatal("project journal collision", d, err)
	}
}

func checkCycleNoticeWatch(t *testing.T) {
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	seedTask(t, w.home)
	seedTask(t, w.other)
	writeCycleFixture(t, w.b, w.other, 1)
	_, id := addPushDevice(t, p, "https://one.ts.net", "cycle")
	// Both initial history and later additions use the real watcher read/record boundary.
	w.control.signals.commits = &noticeCommits{paths: map[string]bool{}, pending: map[string]bool{}, wake: make(chan struct{}, 1)}
	watch := &noticeWatch{projects: map[string]*noticeProjectWatch{}, failed: map[string]bool{}, push: p, control: w.control}
	designOK(t, watch.refresh(true))
	defer func() {
		for _, project := range watch.projects {
			designOK(t, watch.close(project))
		}
	}()
	watch.check(w.ctx, map[string]bool{}, true)
	if d := pushWatchData(t, p); d.Seq != 0 || len(d.Journal) != 0 {
		t.Fatal("baseline history was sent", d)
	}
	writeCycleFixture(t, w.project, w.home, 1)
	before, err := w.home.Task(w.ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	p.write = func(string, any) error { return errors.New("journal denied") }
	watch.check(w.ctx, map[string]bool{}, true)
	if d := pushWatchData(t, p); d.Seq != 0 {
		t.Fatal("failed journal advanced key", d)
	}
	inbox := consoleData{}
	designOK(t, consoleCycleInbox(w.ctx, w.home, &inbox))
	if len(watch.failed) != 1 || len(inbox.Inbox) != 1 {
		t.Fatal("journal failure affected source", watch.failed, inbox.Inbox)
	}
	p.write = pushWrite
	watch.check(w.ctx, map[string]bool{}, false)
	d := pushWatchData(t, p)
	if d.Seq != 1 || len(d.Journal) != 1 || len(watch.failed) != 0 {
		t.Fatal("watch did not complete failed record", d, watch.failed)
	}
	watch.check(w.ctx, map[string]bool{}, true)
	if d := pushWatchData(t, p); d.Seq != 1 {
		t.Fatal("watch duplicated first event", d)
	}
	status := http.StatusServiceUnavailable
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var sends sync.WaitGroup
	designOK(t, p.sendPending(w.ctx, &sends, nil))
	sends.Wait()
	if d := pushWatchData(t, p); d.Positions[id] != 0 || len(d.Journal) != 1 {
		t.Fatal("send failure advanced position", d)
	}
	status = http.StatusCreated
	designOK(t, p.sendPending(w.ctx, &sends, nil))
	sends.Wait()
	if d := pushWatchData(t, p); d.Positions[id] != 1 {
		t.Fatal("pending cycle was not sent", d)
	}
	after, err := w.home.Task(w.ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("notification failure changed Task", before, after, err)
	}
}
