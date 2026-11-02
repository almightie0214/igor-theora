package main

import (
	"encoding/json"
	"errors"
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
	t.Run("key record and delivery", checkCycleNoticeWatch)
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
	p := checkCycleNoticeLanguages(t, home, dir, s, key)
	checkCycleNoticeCompletion(t, dir, s, p, key)
	task, err := s.Task(t.Context(), ref)
	if err != nil || task.Status != graph.Done {
		t.Fatal(task, err)
	}
}

func checkCycleNoticeLanguages(t *testing.T, home, dir string, s *store.Store, key string) *pushStore {
	p := newPushStore(t.TempDir())
	source := consoleProjectSources(dir).Sources[0]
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
		want := []pushNotice{{Key: key, Project: source.ID}}
		if !reflect.DeepEqual(notices, want) {
			t.Fatal("wrong cycle key", notices, want)
		}
		_, err = p.recordNotices(notices)
		designOK(t, err)
		p = newPushStore(p.home)
		d, err := p.data()
		if err != nil || !d.Keys[source.ID+"\x00"+key] {
			t.Fatal("language/restart lost the key", d, err)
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
	fresh, err := p.recordNotices(notices)
	if err != nil || fresh {
		t.Fatal("second cycle asked for a push", fresh, err)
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
		_, err = p.recordNotices(notices)
		designOK(t, err)
	}
	before, err := sb.Task(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	dismissConsoleKeys(t, designFresh(b, sb), rowsB[0]["key"].(string))
	after, err := sb.Task(t.Context(), graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || !reflect.DeepEqual(before, after) || len(consoleInboxOf(t, sb, b)) != 0 || len(consoleInboxOf(t, sa, a)) != 1 {
		t.Fatal("dismiss crossed source or changed Task", before, after, err)
	}
	d, err := p.data()
	if err != nil || !d.Keys["a\x00"+rowsA[0]["key"].(string)] || !d.Keys["b\x00"+rowsB[0]["key"].(string)] {
		t.Fatal("project key collision", d, err)
	}
}

func checkCycleNoticeWatch(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	seedTask(t, w.home)
	seedTask(t, w.other)
	writeCycleFixture(t, w.b, w.other, 1)
	addPushDevice(t, p, "https://one.ts.net", "cycle")
	// Both initial history and later additions use the real watcher read/record boundary.
	w.control.signals.commits = &noticeCommits{paths: map[string]bool{}, pending: map[string]bool{}, wake: make(chan struct{}, 1)}
	watch := &noticeWatch{projects: map[string]*noticeProjectWatch{}, failed: map[string]bool{}, push: p, control: w.control}
	designOK(t, watch.refresh(true))
	defer func() {
		for _, project := range watch.projects {
			designOK(t, watch.close(project))
		}
	}()
	watch.check(ctx, map[string]bool{}, true)
	baseline := pushWatchData(t, p)
	writeCycleFixture(t, w.project, w.home, 1)
	before, err := w.home.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	designOK(t, err)
	p.write = func(string, any) error { return errors.New("journal denied") }
	watch.check(ctx, map[string]bool{}, true)
	if d := pushWatchData(t, p); !reflect.DeepEqual(d, baseline) {
		t.Fatal("failed record advanced key", d)
	}
	inbox := consoleData{}
	designOK(t, consoleCycleInbox(ctx, w.home, &inbox))
	if len(watch.failed) != 1 || len(inbox.Inbox) != 1 {
		t.Fatal("record failure affected source", watch.failed, inbox.Inbox)
	}
	p.write = pushWrite
	watch.check(ctx, map[string]bool{}, false)
	d := pushWatchData(t, p)
	if len(d.Keys) != len(baseline.Keys)+1 || len(watch.failed) != 0 {
		t.Fatal("watch did not complete failed record", d, watch.failed)
	}
	watch.check(ctx, map[string]bool{}, true)
	if d := pushWatchData(t, p); len(d.Keys) != len(baseline.Keys)+1 {
		t.Fatal("watch duplicated first event", d)
	}
	status := http.StatusServiceUnavailable
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var sends sync.WaitGroup
	designOK(t, p.sendPending(ctx, &sends, true))
	sends.Wait()
	if config, _, err := p.config(); err != nil || len(config.Devices) != 1 {
		t.Fatal("send failure removed the device", config.Devices, err)
	}
	status = http.StatusCreated
	designOK(t, p.sendPending(ctx, &sends, true))
	sends.Wait()
	after, err := w.home.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("notification failure changed Task", before, after, err)
	}
}
