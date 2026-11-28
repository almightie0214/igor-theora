package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkPushTaskQuestions(t *testing.T) {
	s := pushNoticeStore(t)
	ref := seedTask(t, s)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	ctx, at := t.Context(), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	parent, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	designOK(t, err)
	old := pushQuestionSource(t, s, ref, parent, true, at)
	first := pushQuestionSource(t, s, ref, parent, false, at)
	second := pushQuestionSource(t, s, ref, parent, false, at)
	p := newPushStore(t.TempDir())
	pushQuestionKeys(t, p, s, false)
	chat, secondTurn, err := s.CompleteTaskQuestion(ctx, ref, second, "", "sandbox", "T-1 · 필요: 새 질문\n이유: 사람 선택\n추천: 답해 주세요", at)
	designOK(t, err)
	_, firstTurn, err := s.CompleteTaskQuestion(ctx, ref, first, "", "sandbox", "낮은 seq의 늦은 표시", at)
	designOK(t, err)
	pushQuestionKeys(t, p, s, true, fmt.Sprintf("turn:%d", secondTurn), fmt.Sprintf("turn:%d", firstTurn))
	_, oldTurn, err := s.CompleteTaskQuestion(ctx, ref, old, "", "sandbox", "기존 미답 원문", at)
	designOK(t, err)
	// The old-format question is recorded as a baseline key without requesting a push.
	pushQuestionKeys(t, p, s, false, fmt.Sprintf("turn:%d", secondTurn), fmt.Sprintf("turn:%d", firstTurn), fmt.Sprintf("turn:%d", oldTurn))
	_, _, err = s.AddDesignTurn(ctx, chat, store.DesignTurnInput{Text: "내가 쓴 답"}, at)
	designOK(t, err)
	pushQuestionKeys(t, p, s, false)
	p = newPushStore(p.home)
	_, _, err = s.CompleteTaskQuestion(ctx, ref, second, "", "sandbox", "T-1 · 필요: 새 질문\n이유: 사람 선택\n추천: 답해 주세요", at)
	designOK(t, err)
	pushQuestionKeys(t, p, s, false)
	d := pushWatchData(t, p)
	if !d.Keys["source & one\x00"+fmt.Sprintf("turn:%d", oldTurn)] {
		t.Fatal("기존 미답의 늦은 연결을 key로 저장하지 않음", d)
	}
}

// A Goal room's notification carries the Goal's current title; the target and tag stay the room.
func checkPushGoalRoom(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx, at := t.Context(), time.Now()
	chat := consoleReadyDesign(t, s)
	_, _, err := s.RegisterReadyDesign(ctx, chat, "D-1", 1, at)
	designOK(t, err)
	compareSQL(t, compareDB(t, dir), `UPDATE goals SET title='Current Goal title' WHERE id='G-1'`)
	ref := graph.TaskRef{GoalID: "G-1", ID: "T-1"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	parent, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	designOK(t, err)
	question := pushQuestionSource(t, s, ref, parent, false, at)
	room, questionTurn, err := s.CompleteTaskQuestion(ctx, ref, question, "", "sandbox", "question for this Goal", at)
	designOK(t, err)
	if room != chat {
		t.Fatal("question did not post into the registered conversation", room, chat)
	}
	const source = "test-source"
	notices, err := pushProjectNotices(ctx, s, consoleProjectSource{ID: source})
	designOK(t, err)
	key := fmt.Sprintf("turn:%d", questionTurn)
	expected := pushMessage{Title: "Current Goal title", Body: "question for this Goal", URL: fmt.Sprintf("/design/%d?source=%s", chat, source), Tag: fmt.Sprintf("theora:chat:%s:%d", source, chat)}
	for _, n := range notices {
		if n.Key != key {
			continue
		}
		if got := pushChatMessage(n); got != expected {
			t.Fatalf("%s: %+v, want %+v", n.Key, got, expected)
		}
		return
	}
	t.Fatal("missing Goal-room notification", key, notices)
}

func pushQuestionSource(t *testing.T, s *store.Store, ref graph.TaskRef, parent int64, old bool, at time.Time) int64 {
	ctx := t.Context()
	sources, err := s.AdvisorSources(ctx, parent)
	designOK(t, err)
	source, err := s.RecordDecisionQuestion(ctx, parent, fmt.Sprintf("ask-%d", len(sources)), "사람 선택", "이유", 0, at)
	designOK(t, err)
	child, err := s.StartAdvisor(ctx, parent, source.Seq, "question", source.Payload, at)
	designOK(t, err)
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","category":"outcome","need":"선택","reason":"사람 선택","recommendation":"답해 주세요"}`, source.Seq)
	if old {
		result = fmt.Sprintf(`{"request_id":%d,"verdict":"human","summary":"옛 질문","instruction":"옛 추천","reason":"옛 이유"}`, source.Seq)
	}
	designOK(t, s.FinishAdvisor(ctx, child.ID, "succeeded", "", result, at))
	questions, err := s.HumanQuestions(ctx, ref)
	designOK(t, err)
	for _, q := range questions {
		if q.RunID == child.ID {
			return q.Seq
		}
	}
	t.Fatal("missing human question")
	return 0
}

// Recording preserves every source key, including baseline-only questions.
func pushQuestionKeys(t *testing.T, p *pushStore, s *store.Store, fresh bool, keys ...string) {
	notices, err := pushProjectNotices(t.Context(), s, consoleProjectSource{ID: "source & one"})
	designOK(t, err)
	recordPushNotices(t, p, notices, fresh)
	d := pushWatchData(t, p)
	for _, n := range notices {
		if !d.Keys["source & one\x00"+n.Key] {
			t.Fatalf("missing recorded key %q", n.Key)
		}
	}
	if keys == nil {
		return
	}
	for _, key := range keys {
		if !d.Keys["source & one\x00"+key] {
			t.Fatalf("recorded keys = %v, want %v", d.Keys, keys)
		}
	}
}
