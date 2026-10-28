package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestTaskCommandHistory(t *testing.T) {
	t.Run("handover", checkCurrentHandover)
	t.Run("other task", checkHistoryOtherTask)
	for _, source := range []string{"human", "limit"} {
		t.Run("notice "+source, func(t *testing.T) { checkHistoryNotice(t, source) })
	}
	for _, state := range []string{"undecided", "approved", "completed", "denied"} {
		t.Run(state, func(t *testing.T) { checkTaskCommandHistory(t, state) })
	}
}

func checkTaskCommandHistory(t *testing.T, state string) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref, blocking, maestro, key := seedTaskCommandHistory(t, s, state)
	before, err := s.Events(ctx, blocking)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	after, err := s.Events(ctx, blocking)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("events changed: %v %v", after, err)
	}
	checkHistoryTelegram(t, s, key)
	block := Run{ID: blocking, GoalID: ref.GoalID, TaskID: ref.ID}
	current, err := s.MaestroHandover(ctx, block)
	if err != nil || current != 0 {
		t.Fatalf("historical handover=%d err=%v", current, err)
	}
	checkHandedOver(t, s, block, false)
	id, err := s.AddHandoverChat(ctx, ref, maestro, "handover:history", "text", DesignAttachment{}, "", "sandbox", nil, time.Now())
	if err != nil || id != 0 {
		t.Fatalf("historical delivery=%d err=%v", id, err)
	}
	after, err = s.Events(ctx, blocking)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("history changed after lookup: %v %v", after, err)
	}
}

func checkHistoryOtherTask(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ref, blocking := askedTask(t, s)
	maestro := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"ordinary question"}`)
	other := actionRun(t, s, graph.TaskRef{GoalID: ref.GoalID, ID: "b"}, "implement", graph.NeedsInput)
	payload := fmt.Sprintf(`{"run_request":{"argv":["other"],"maestro_run":%d}}`, maestro)
	if err := s.AppendEvent(ctx, other, "note", payload, time.Now()); err != nil {
		t.Fatal(err)
	}
	block := Run{ID: blocking, GoalID: ref.GoalID, TaskID: ref.ID}
	checkHandedOver(t, s, block, true)
	current, err := s.MaestroHandover(ctx, block)
	if err != nil || current != maestro {
		t.Fatalf("current handover=%d err=%v", current, err)
	}
	notices, err := s.HumanMaestroNotices(ctx, ref.GoalID)
	if err != nil || len(notices) != 1 || notices[0].Text != "ordinary question" {
		t.Fatalf("human notices=%+v err=%v", notices, err)
	}
}

func checkHistoryNotice(t *testing.T, source string) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "notice.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref, blocking := askedTask(t, s)
	if source == "human" {
		endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"ordinary question"}`)
	}
	maestro := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"historical command"}`)
	payload := fmt.Sprintf(`{"run_request":{"argv":["do-not-execute"],"maestro_run":%d}}`, maestro)
	if err := s.AppendEvent(ctx, blocking, "note", payload, time.Now()); err != nil {
		t.Fatal(err)
	}
	var limitSeq int64
	if source == "limit" {
		if err := s.AppendEvent(ctx, blocking, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
		events, err := s.Events(ctx, blocking)
		if err != nil {
			t.Fatal(err)
		}
		limitSeq = events[len(events)-1].Seq
	}
	before, err := s.Events(ctx, blocking)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkHistoryNoticeRead(t, s, ref, blocking, source, limitSeq, before)
}

func checkHistoryNoticeRead(t *testing.T, s *Store, ref graph.TaskRef, blocking int64, source string, limitSeq int64, before []Event) {
	ctx := context.Background()
	checkHandedOver(t, s, Run{ID: blocking, GoalID: ref.GoalID, TaskID: ref.ID}, true)
	notices, err := s.MaestroNotices(ctx, ref.GoalID)
	if err != nil || len(notices) != 1 || notices[0].Text != "historical command" {
		t.Fatalf("history notice=%+v err=%v", notices, err)
	}
	human, err := s.HumanMaestroNotices(ctx, ref.GoalID)
	if err != nil || len(human) != 1 {
		t.Fatalf("human notices=%+v err=%v", human, err)
	}
	want := notices[0]
	want.Action, want.Text, want.To = "", "", ""
	if !reflect.DeepEqual(human[0], want) || human[0].Limit != (source == "limit") || human[0].LimitSeq != limitSeq {
		t.Fatalf("human notice=%+v want=%+v limitSeq=%d", human[0], want, limitSeq)
	}
	after, err := s.Events(ctx, blocking)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("history changed: %+v %v", after, err)
	}
}

func checkHistoryTelegram(t *testing.T, s *Store, key string) {
	ctx := context.Background()
	known, err := s.TelegramMessageKnown(ctx, 42, 17)
	if err != nil || !known {
		t.Fatalf("message missing: %v %v", known, err)
	}
	known, err = s.HasTelegramMessage(ctx, key)
	if err != nil || !known {
		t.Fatalf("key missing: %v %v", known, err)
	}
}

func seedTaskCommandHistory(t *testing.T, s *Store, state string) (graph.TaskRef, int64, int64, string) {
	ctx := context.Background()
	ref, blocking := askedTask(t, s)
	maestro := endedMaestro(t, s, ref, "succeeded", "", `{"action":"escalate","to":"human","reason":"approve"}`)
	payload := fmt.Sprintf(`{"run_request":{"argv":["do-not-execute"],"reason":"historic","by":"maestro","maestro_run":%d}}`, maestro)
	if err := s.AppendEvent(ctx, blocking, "note", payload, time.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, blocking)
	if err != nil {
		t.Fatal(err)
	}
	seq := events[len(events)-1].Seq
	if state != "undecided" {
		approval := fmt.Sprintf(`{"run_approval":{"request":%d,"approve":%t,"by":"human"}}`, seq, state != "denied")
		if err := s.AppendEvent(ctx, blocking, "note", approval, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if state == "completed" {
		result := fmt.Sprintf(`{"run_result":{"request":%d,"exit":0,"output":"historical output"}}`, seq)
		if err := s.AppendEvent(ctx, blocking, "note", result, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	key := fmt.Sprintf("request:%s/%s:%d", ref.GoalID, ref.ID, seq)
	if err := s.SaveTelegramMessage(ctx, TelegramMessage{Key: key, ChatID: 42, MessageID: 17, Task: ref, SentAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return ref, blocking, maestro, key
}
