package store

import (
	"context"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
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
	} {
		_, err := s.db.ExecContext(ctx, `INSERT INTO design_turns(chat_id,text,created_at,answer,notice,error,delivery,request_id) VALUES(?,?,?, ?,?,?,?,?)`, chat, "전달 입력", timestamp(designAt()), row.answer, row.notice, row.failure, row.delivery, row.request)
		designError(t, err, nil)
	}
	_, _, err := s.AddForwardChat(ctx, "forward:source:1:2:target", DesignTurnInput{Text: "전달 입력", ScopeMode: "sandbox"}, designAt(), false)
	designError(t, err, nil)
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
	checkDesignNoticeRows(t, notices, run, chat)
	_, err = s.DecideAssistantAsk(ctx, run, 12, "deny", "human", designAt())
	designError(t, err, nil)
	notices, err = s.DesignNotices(ctx)
	designError(t, err, nil)
	if len(notices) != 5 {
		t.Fatalf("decided approval still visible: %+v", notices)
	}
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
	checkDesignNoticeSources(t)
	checkDesignNoticeOldInput(t)
	checkFailureChoiceNoticeKeep(t)
}

func checkFailureChoiceNoticeKeep(t *testing.T) {
	ctx, at := context.Background(), designAt()
	s := newStore(t)
	ref := addTasks(t, s)
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	keepRun := actionRun(t, s, ref, "implement", graph.GateFailed)
	nextRun := actionRun(t, s, ref, "implement", graph.GateFailed)
	splitRun := actionRun(t, s, ref, "capture", graph.EmptyCandidate)
	legacyRun := actionRun(t, s, ref, "capture", graph.EmptyCandidate)
	for _, ev := range []struct {
		run     int64
		payload string
	}{
		{keepRun, `{"model_start":{"provider":"p","model":"a"},"run_turn":{"entry":"fresh","streak":0}}`},
		{keepRun, `{"model_turn":{"source_run":1,"attempt":2,"generation":1,"basis_provider":"p","basis_model":"a","step":1,"keep":true}}`},
		{keepRun, `{"failure_choice":{"choice":"continue","failure":"gate_failed","tasks":0,"fallback":false}}`},
		{nextRun, `{"model_start":{"provider":"p","model":"a"}}`},
		{nextRun, `{"model_turn":{"source_run":2,"attempt":3,"generation":1,"basis_provider":"p","basis_model":"a","step":2}}`},
		{nextRun, `{"failure_choice":{"choice":"continue","failure":"gate_failed","tasks":0,"fallback":false}}`},
		{splitRun, `{"failure_choice":{"choice":"split","failure":"empty_candidate","tasks":2,"fallback":false}}`},
		{legacyRun, `{"model_turn":{"source_run":4,"attempt":2,"generation":1,"basis_provider":"p","basis_model":"a"}}`},
		{legacyRun, `{"failure_choice":{"choice":"continue","failure":"empty_candidate","tasks":0,"fallback":false}}`},
	} {
		designError(t, s.AppendEvent(ctx, ev.run, "note", ev.payload, at), nil)
	}
	notices, err := s.FailureChoiceNotices(ctx)
	designError(t, err, nil)
	want := []struct {
		run  int64
		keep bool
	}{{keepRun, true}, {nextRun, false}, {splitRun, false}, {legacyRun, false}}
	if len(notices) != len(want) {
		t.Fatalf("notices = %+v", notices)
	}
	for i, w := range want {
		if notices[i].SourceRun != w.run || notices[i].Keep != w.keep {
			t.Fatalf("notice[%d] = %+v; want run=%d keep=%v", i, notices[i], w.run, w.keep)
		}
	}
}

func checkDesignNoticeOldInput(t *testing.T) {
	ctx, at := context.Background(), designAt()
	for _, tainted := range []bool{false, true} {
		t.Run(fmt.Sprintf("opposite input tainted=%t", tainted), func(t *testing.T) {
			s := newStore(t)
			created, turn, err := s.AddTopicChat(ctx, 10, 20, tainted, DesignTurnInput{Text: "engine input", ScopeMode: "sandbox"}, at)
			designError(t, err, nil)
			other, old := newDesignChat(t, s, "user input", at)
			request := "carried:10:20"
			if tainted {
				request = "newchat:10:20"
			}
			_, err = s.db.ExecContext(ctx, `UPDATE design_turns SET request_id=? WHERE id=?`, request, old)
			designError(t, err, nil)
			rows, err := s.DesignNotices(ctx)
			designError(t, err, nil)
			if len(rows) != 1 || rows[0].ChatID != created || rows[0].Key != fmt.Sprintf("delivery:%d", turn) {
				t.Fatal(rows)
			}
			designError(t, s.DeleteDesignChat(ctx, created), nil)
			rows, err = s.DesignNotices(ctx)
			designError(t, err, nil)
			if len(rows) != 0 {
				t.Fatal("deleted owner promoted old user input", other, rows)
			}
		})
	}
}

func checkDesignNoticeRows(t *testing.T, notices []DesignNotice, run, chat int64) {
	if notices[0].Text != "답\n\n안내" || notices[1].Text != "안내만" || notices[2].Text != "오류" || notices[3].Text != "옛 분석" || notices[4].Text != "전달 입력" || notices[5].Key != fmt.Sprintf("approval:%d:12", run) || notices[5].ChatID != chat || notices[5].Text != "승인 이유" {
		t.Fatalf("notices=%+v", notices)
	}
}

func checkDesignNoticeSources(t *testing.T) {
	ctx, at := context.Background(), designAt()
	s := newStore(t)
	for i, request := range []string{"newchat:11:12", "carried:21:22", "forward:src:31:32:dst"} {
		chat, turn := newDesignChat(t, s, "old input", at)
		_, err := s.db.ExecContext(ctx, `UPDATE design_turns SET request_id=?,answer='old answer',delivery='done' WHERE id=?`, request, turn)
		designError(t, err, nil)
		var gotChat, gotTurn int64
		if i == 2 {
			gotChat, gotTurn, err = s.AddForwardChat(ctx, request, DesignTurnInput{Text: "other", ScopeMode: "sandbox"}, at, true)
		} else {
			gotChat, gotTurn, err = s.AddTopicChat(ctx, int64(11+10*i), int64(12+10*i), i == 0, DesignTurnInput{Text: "other", ScopeMode: "sandbox"}, at)
		}
		designError(t, err, nil)
		if gotChat != chat || gotTurn != turn {
			t.Fatal("old input not returned", chat, turn, gotChat, gotTurn)
		}
		marked, err := chatMark(ctx, s.db, fmt.Sprintf("delivery:%d:%d", chat, turn))
		if err != nil || marked {
			t.Fatal("old input gained source", marked, err)
		}
	}
	for i := 0; i < 4; i++ {
		input := DesignTurnInput{Text: fmt.Sprintf("new %d", i), ScopeMode: "sandbox"}
		var err error
		if i < 2 {
			_, _, err = s.AddTopicChat(ctx, int64(50+i), 60, i == 1, input, at)
		} else {
			_, _, err = s.AddForwardChat(ctx, fmt.Sprintf("forward:src:%d:60:dst", i), input, at, i == 3)
		}
		designError(t, err, nil)
	}
	rows, err := s.DesignNotices(ctx)
	designError(t, err, nil)
	if len(rows) != 7 {
		t.Fatal("old completions or actual sources missing", rows)
	}
	for i, row := range rows {
		if i < 3 && row.Text != "old answer" || i >= 3 && row.Text != fmt.Sprintf("new %d", i-3) {
			t.Fatal("wrong notice", i, row)
		}
	}
}

func checkDesignNoticeDelivery(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	deletedChat, _, err := s.AddTopicChat(ctx, 70, 80, false, DesignTurnInput{Text: "deleted", ScopeMode: "sandbox"}, designAt())
	designError(t, err, nil)
	designError(t, s.DeleteDesignChat(ctx, deletedChat), nil)
	chat, _ := newDesignChat(t, s, "my input", designAt())
	_, err = s.db.ExecContext(ctx, `UPDATE design_turns SET request_id='newchat:70:80' WHERE chat_id=?`, chat)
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
