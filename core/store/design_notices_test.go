package store

import (
	"context"
	"fmt"
	"testing"
)

func TestDesignNotices(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	chat, first := newDesignChat(t, s, "대화", designAt())
	for _, row := range []struct {
		answer                             any
		notice, failure, delivery, request string
	}{
		{"답", "안내", "", "done", ""},
		{nil, "안내만", "", "done", ""},
		{nil, "", "오류", "done", ""},
		{nil, "", "", "ready", ""},
		{"", "끼어들기", "", "steered", ""},
		{nil, "", DesignTurnStopped, "done", ""},
		{"옛 분석", "", "", "done", "handover:g/t:1"},
		{nil, "", "", "ready", "forward:source:1:2:target"},
	} {
		_, err := s.db.ExecContext(ctx, `INSERT INTO design_turns(chat_id,text,created_at,answer,notice,error,delivery,request_id) VALUES(?,?,?, ?,?,?,?,?)`, chat, "전달 입력", timestamp(designAt()), row.answer, row.notice, row.failure, row.delivery, row.request)
		designError(t, err, nil)
	}
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: designAt()})
	designError(t, err, nil)
	_, err = s.db.ExecContext(ctx, `UPDATE design_turns SET run_id=? WHERE id=?`, run, first)
	designError(t, err, nil)
	_, err = s.db.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',?)`, run, timestamp(designAt()), `{"assistant_ask":{"seq":12,"kind":"write","reason":"승인 이유"}}`)
	designError(t, err, nil)
	notices, err := s.DesignNotices(ctx)
	designError(t, err, nil)
	if len(notices) != 6 {
		t.Fatalf("notices=%+v", notices)
	}
	if notices[0].Text != "답\n\n안내" || notices[1].Text != "안내만" || notices[2].Text != "오류" || notices[3].Text != "옛 분석" || notices[4].Text != "전달 입력" || notices[5].Key != fmt.Sprintf("approval:%d:12", run) || notices[5].ChatID != chat || notices[5].Text != "승인 이유" {
		t.Fatalf("notices=%+v", notices)
	}
	_, err = s.DecideAssistantAsk(ctx, run, 12, "deny", "human", designAt())
	designError(t, err, nil)
	_, err = s.db.ExecContext(ctx, `UPDATE design_turns SET answer='늦은 답',delivery='done',unread=0 WHERE id=?`, first)
	designError(t, err, nil)
	notices, err = s.DesignNotices(ctx)
	designError(t, err, nil)
	if len(notices) != 6 || notices[0].Key != fmt.Sprintf("turn:%d", first) || notices[0].Text != "늦은 답" {
		t.Fatalf("late completion or decided approval: %+v", notices)
	}
	cancel, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.DesignNotices(cancel); err == nil {
		t.Fatal("cancelled read succeeded")
	}
	checkDesignNoticeDelivery(t)
}

func checkDesignNoticeDelivery(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	_, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{Text: "my input", RequestID: "newchat:70:80", ScopeMode: "sandbox"}, designAt())
	designError(t, err, nil)
	rows, err := s.DesignNotices(ctx)
	designError(t, err, nil)
	if len(rows) != 0 {
		t.Fatal(rows)
	}
	_, turn, err := s.AddTopicChat(ctx, 10, 20, false, DesignTurnInput{Text: "delivered", ScopeMode: "sandbox"}, designAt())
	designError(t, err, nil)
	rows, err = s.DesignNotices(ctx)
	designError(t, err, nil)
	if len(rows) != 1 || rows[0].Key != fmt.Sprintf("delivery:%d", turn) {
		t.Fatal(rows)
	}
	designError(t, s.AnswerDesignTurn(ctx, turn, 0, "answer", DesignTurnMeta{}, designAt()), nil)
	rows, err = s.DesignNotices(ctx)
	designError(t, err, nil)
	if len(rows) != 2 || rows[0].Key != fmt.Sprintf("delivery:%d", turn) || rows[1].Key != fmt.Sprintf("turn:%d", turn) {
		t.Fatal(rows)
	}
}
