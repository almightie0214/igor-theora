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
	t.Run("history and languages", checkChoiceNoticeHistory)
	t.Run("goal review stopped", checkGoalReviewStoppedNotice)
	t.Run("keep and next wording", checkChoiceNoticeKeep)
	t.Run("project isolation and dismiss", checkChoiceNoticeSources)
	t.Run("key record and delivery", checkChoiceNoticeWatch)
}

func checkChoiceNoticeKeep(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	keepRun, _ := writeChoiceFixture(t, dir, s, 1, "continue")
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Format(time.RFC3339)
	compareSQL(t, compareDB(t, dir), `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, keepRun, at, `{"model_start":{"provider":"p","model":"a"}}`)
	compareSQL(t, compareDB(t, dir), `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, keepRun, at, `{"model_turn":{"source_run":1,"attempt":2,"generation":1,"basis_provider":"p","basis_model":"a","step":1,"keep":true}}`)
	nextRun, _ := writeChoiceFixture(t, dir, s, 2, "continue")
	compareSQL(t, compareDB(t, dir), `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, nextRun, at, `{"model_turn":{"source_run":2,"attempt":3,"generation":1,"basis_provider":"p","basis_model":"a","step":2}}`)
	writeChoiceFixture(t, dir, s, 3, "split")
	legacyRun, _ := writeChoiceFixture(t, dir, s, 4, "continue")
	compareSQL(t, compareDB(t, dir), `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, legacyRun, at, `{"model_turn":{"source_run":4,"attempt":5,"generation":1,"basis_provider":"p","basis_model":"a"}}`)

	notices, err := s.FailureChoiceNotices(t.Context())
	designOK(t, err)
	if len(notices) != 4 || !notices[0].Keep || notices[1].Keep || notices[2].Keep || notices[3].Keep {
		t.Fatalf("keep flags = %+v", notices)
	}
	wantKo := []string{
		"task: empty_candidate — 같은 모델로 새로 시도한다",
		"task: empty_candidate — 다음 모델로 다시 시도한다",
		"task: 재시도도 실패 — 2개 Task로 나눴다",
		"task: empty_candidate — 다음 모델로 다시 시도한다",
	}
	for i, n := range notices {
		if got := choiceNoticeText("ko", n); got != wantKo[i] {
			t.Fatalf("notice[%d] = %q; want %q", i, got, wantKo[i])
		}
	}
	for _, sample := range []store.FailureChoiceNotice{
		{TaskTitle: "T", Choice: "continue", Failure: "gate_failed", Keep: true},
		{TaskTitle: "T", Choice: "continue", Fallback: true, Keep: true},
	} {
		ko := choiceNoticeText("ko", sample)
		for _, language := range lang.Languages() {
			designOK(t, lang.Save(home, language.Code))
			if got := choiceNoticeText(language.Code, sample); language.Code != "ko" && got == ko {
				t.Fatalf("missing translation for %q in %s", ko, language.Code)
			}
		}
	}
}

func checkGoalReviewStoppedNotice(t *testing.T) {
	home := projectHome(t)
	stopped := store.FailureChoiceNotice{TaskTitle: "Goal 최종 검토", Choice: "goal_review_stopped", Failure: string(graph.CompactionFailed), SourceRun: 42}
	ko := choiceNoticeText("ko", stopped)
	wantKo := "Goal 최종 검토: compaction_failed 반복 — Goal 리뷰를 멈췄다(run 42), start로 다시 시작"
	if ko != wantKo {
		t.Fatalf("ko text = %q, want %q", ko, wantKo)
	}
	for _, language := range lang.Languages() {
		designOK(t, lang.Save(home, language.Code))
		got := choiceNoticeText(language.Code, stopped)
		if language.Code != "ko" && got == ko {
			t.Fatalf("missing goal_review_stopped translation for %s", language.Code)
		}
	}
	// Existing continue (default), split, and fallback notices keep their wording.
	if got := choiceNoticeText("ko", store.FailureChoiceNotice{TaskTitle: "T", Choice: "continue", Failure: "gate_failed"}); got != "T: gate_failed — 다음 모델로 다시 시도한다" {
		t.Fatalf("default notice changed: %q", got)
	}
	if got := choiceNoticeText("ko", store.FailureChoiceNotice{TaskTitle: "T", Choice: "split", Tasks: 3}); got != "T: 재시도도 실패 — 3개 Task로 나눴다" {
		t.Fatalf("split notice changed: %q", got)
	}
	if got := choiceNoticeText("ko", store.FailureChoiceNotice{TaskTitle: "T", Choice: "continue", Fallback: true}); got != "T: 나누기 실패 — 다음 모델로 다시 시도한다" {
		t.Fatalf("fallback notice changed: %q", got)
	}
}

// writeChoiceFixture records one exhausted capture failure and its failure-choice note.
func writeChoiceFixture(t *testing.T, project string, s *store.Store, attempt int, choice string) (int64, int) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	compareSQL(t, compareDB(t, project), `UPDATE tasks SET status='running',attempt=?,execution_selected=1,command_generation=1 WHERE goal_id='G-1' AND id='T-1'`, attempt)
	id, err := s.StartRun(t.Context(), store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: attempt, Round: 1, Stage: "capture", StartedAt: at})
	designOK(t, err)
	designOK(t, s.FinishRun(t.Context(), id, "failed", graph.EmptyCandidate, `{}`, at))
	payload, err := json.Marshal(map[string]any{"failure_choice": map[string]any{
		"choice": choice, "failure": string(graph.EmptyCandidate), "tasks": 2, "fallback": false}})
	designOK(t, err)
	compareSQL(t, compareDB(t, project), `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, id, at.Format(time.RFC3339), string(payload))
	return id, attempt
}

func checkChoiceNoticeHistory(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	if rows := consoleInboxOf(t, s, dir); len(rows) != 0 {
		t.Fatal("absent choices must not be inferred", rows)
	}
	source, _ := writeChoiceFixture(t, dir, s, 1, "continue")
	first := consoleInboxOf(t, s, dir)
	if len(first) != 1 || first[0]["kind"] != "failure_choice" || first[0]["run"] != float64(source) || first[0]["task"] != "T-1" {
		t.Fatal("missing source-bound notice", first)
	}
	notices, err := s.FailureChoiceNotices(t.Context())
	designOK(t, err)
	key := notices[0].Key
	if first[0]["key"] != key || first[0]["at"] != "2026-01-02T03:04:05Z" {
		t.Fatal(first)
	}
	if first[0]["text"] != "task: empty_candidate — 다음 모델로 다시 시도한다" {
		t.Fatal(first[0]["text"])
	}
	p := checkChoiceNoticeLanguages(t, home, dir, s, notices[0])
	checkChoiceNoticeCompletion(t, dir, s, p, key)
	task, err := s.Task(t.Context(), ref)
	if err != nil || task.Status != graph.Done {
		t.Fatal(task, err)
	}
}

func checkChoiceNoticeLanguages(t *testing.T, home, dir string, s *store.Store, notice store.FailureChoiceNotice) *pushStore {
	p := newPushStore(t.TempDir())
	source := consoleProjectSources(dir).Sources[0]
	for _, language := range lang.Languages() {
		designOK(t, lang.Save(home, language.Code))
		rows := consoleInboxOf(t, s, dir)
		text := choiceNoticeText(language.Code, notice)
		if len(rows) != 1 || rows[0]["key"] != notice.Key || rows[0]["text"] != text {
			t.Fatal(language.Code, rows)
		}
		if language.Code != "ko" && text == choiceNoticeText("ko", notice) {
			t.Fatal("missing choice translation", language.Code)
		}
		notices, err := pushProjectNotices(t.Context(), s, source)
		designOK(t, err)
		want := []pushNotice{{Key: notice.Key, Project: source.ID}}
		if !reflect.DeepEqual(notices, want) {
			t.Fatal("wrong choice key", notices, want)
		}
		err = p.recordNotices(notices)
		designOK(t, err)
		p = newPushStore(p.home)
		d, err := p.data()
		if err != nil || !d.Keys[source.ID+"\x00"+notice.Key] {
			t.Fatal("language/restart lost the key", d, err)
		}
	}
	return p
}

func choiceNoticeKeys(rows []consoleRow) []string {
	keys := []string{}
	for _, row := range rows {
		if row["kind"] == "failure_choice" {
			keys = append(keys, row["key"].(string))
		}
	}
	return keys
}

func pushChoiceKeys(notices []pushNotice) []string {
	keys := []string{}
	for _, n := range notices {
		if strings.HasPrefix(n.Key, "failure-choice:") {
			keys = append(keys, n.Key)
		}
	}
	return keys
}

func assertChoiceState(t *testing.T, dir string, s, read *store.Store, source consoleProjectSource, wantKeys []string, wantInbox int) {
	t.Helper()
	rows := consoleInboxOf(t, s, dir)
	if wantInbox >= 0 && len(rows) != wantInbox {
		t.Fatalf("inbox rows = %v, want %d", rows, wantInbox)
	}
	if got := choiceNoticeKeys(rows); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("inbox choice keys = %v, want %v", got, wantKeys)
	}
	notices, err := pushProjectNotices(t.Context(), read, source)
	designOK(t, err)
	if got := pushChoiceKeys(notices); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("push choice keys = %v, want %v", got, wantKeys)
	}
}

func checkChoiceNoticeCompletion(t *testing.T, dir string, s *store.Store, p *pushStore, key string) {
	writeChoiceFixture(t, dir, s, 2, "split")
	compareSQL(t, compareDB(t, dir), `UPDATE tasks SET title='renamed' WHERE goal_id='G-1' AND id='T-1'`)
	rows := consoleInboxOf(t, s, dir)
	split, err := s.FailureChoiceNotices(t.Context())
	designOK(t, err)
	if len(split) != 2 || len(rows) != 2 || rows[0]["key"] != key || rows[0]["task_title"] != "renamed" || rows[1]["text"] != choiceNoticeText(lang.Current(), split[1]) {
		t.Fatal("later step or rename changed an earlier event", rows)
	}
	read, err := store.OpenReadOnly(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer read.Close()
	source := consoleProjectSources(dir).Sources[0]
	notices, err := pushProjectNotices(t.Context(), read, source)
	designOK(t, err)
	recordPushNotices(t, p, notices, true)
	recordPushNotices(t, p, notices, false)

	wantKeys := []string{key, split[1].Key}
	compareSQL(t, compareDB(t, dir), `UPDATE tasks SET status='blocked',blocked_reason='manual hold' WHERE goal_id='G-1' AND id='T-1'`)
	assertChoiceState(t, dir, s, read, source, wantKeys, -1)

	compareSQL(t, compareDB(t, dir), `UPDATE tasks SET status='blocked',blocked_reason='closed: user closed' WHERE goal_id='G-1' AND id='T-1'`)
	assertChoiceState(t, dir, s, read, source, []string{}, 0)

	compareSQL(t, compareDB(t, dir), `UPDATE tasks SET status='done',blocked_reason='' WHERE goal_id='G-1' AND id='T-1'`)
	assertChoiceState(t, dir, s, read, source, []string{}, 0)

	history, err := s.FailureChoiceNotices(t.Context())
	designOK(t, err)
	if len(history) != 2 || history[0].Key != key || history[0].Choice != "continue" || history[1].Choice != "split" {
		t.Fatal("history query dropped finished task choices", history)
	}
}

func checkChoiceNoticeSources(t *testing.T) {
	projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	for i, s := range []*store.Store{sa, sb} {
		seedTask(t, s)
		writeChoiceFixture(t, []string{a, b}[i], s, 1, "continue")
	}
	rowsA, rowsB := consoleInboxOf(t, sa, a), consoleInboxOf(t, sb, b)
	if len(rowsA) != 1 || len(rowsB) != 1 || rowsA[0]["key"] != rowsB[0]["key"] {
		t.Fatal("expected colliding source events", rowsA, rowsB)
	}
	p := newPushStore(t.TempDir())
	for i, s := range []*store.Store{sa, sb} {
		notices, err := pushProjectNotices(t.Context(), s, consoleProjectSource{ID: []string{"a", "b"}[i]})
		designOK(t, err)
		err = p.recordNotices(notices)
		designOK(t, err)
	}
	before, err := sb.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	designOK(t, err)
	dismissConsoleKeys(t, designFresh(b, sb), rowsB[0]["key"].(string))
	after, err := sb.Task(t.Context(), graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	if err != nil || !reflect.DeepEqual(before, after) || len(consoleInboxOf(t, sb, b)) != 0 || len(consoleInboxOf(t, sa, a)) != 1 {
		t.Fatal("dismiss crossed source or changed Task", before, after, err)
	}
	d, err := p.data()
	if err != nil || !d.Keys["a\x00"+rowsA[0]["key"].(string)] || !d.Keys["b\x00"+rowsB[0]["key"].(string)] {
		t.Fatal("project key collision", d, err)
	}
}

func checkChoiceNoticeWatch(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	seedTask(t, w.home)
	seedTask(t, w.other)
	writeChoiceFixture(t, w.b, w.other, 1, "continue")
	addPushDevice(t, p, "https://one.ts.net", "choice")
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
	writeChoiceFixture(t, w.project, w.home, 1, "continue")
	before, err := w.home.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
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
		t.Fatal("watch duplicated the first event", d)
	}
	status := http.StatusServiceUnavailable
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var sends sync.WaitGroup
	designOK(t, p.sendPending(ctx, &sends))
	awaitGroup(t, &sends)
	if config, _, err := p.config(); err != nil || len(config.Devices) != 1 {
		t.Fatal("send failure removed the device", config.Devices, err)
	}
	status = http.StatusCreated
	designOK(t, p.recordNotices([]pushNotice{{Key: "next-general"}}))
	designOK(t, p.sendPending(ctx, &sends))
	awaitGroup(t, &sends)
	after, err := w.home.Task(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("notification failure changed Task", before, after, err)
	}
}
