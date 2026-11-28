package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

// One model response or judge request is one usage row; stored columns are compared so a NULL stays
// distinct from zero.
func TestUsageRows(t *testing.T) {
	t.Run("chat usage", checkChatUsage)
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	run, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.StartRun(ctx, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: run, Attempt: 1, Round: 2, Stage: "review", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []struct {
		run        int64
		kind, data string
	}{
		{run, "model_response", `{"Provider":"codex","Model":"m","Account":"acct","Effort":"high","ServiceTier":"fast","Status":"completed",
		 "Usage":{"Input":100,"CachedInput":40,"Output":5,"Known":{"Input":true,"CachedInput":true,"Output":true}},
		 "Tried":[{"Provider":"xai","Model":"mx","Account":"x1","Usage":{"Input":20,"Known":{"Input":true}}},{"Provider":"xai","Model":"mx"}],
		 "Cache":{"Result":"hit_5_60","PrevInput":80,"PrevInputKnown":true,"Kept":true}}`},
		{run, "model_response", `{"Provider":"claude","Model":"m","Refresh":true,"Usage":{"Input":3,"Output":1,"Known":{"Input":true,"Output":true}}}`},
		{lane, "note", `{"provider_tried":[{"Provider":"xai","Model":"mx","Account":"x1","Usage":{"Input":9,"Known":{"Input":true}}}]}`},
		{run, "model_request", `{"Provider":"codex","Model":"m"}`},
	} {
		if err := s.AppendEvent(ctx, event.run, event.kind, event.data, at); err != nil {
			t.Fatal(err)
		}
	}
	cost := .5
	for _, call := range []JudgeCall{
		{At: at, Purpose: "relevant_files", GoalID: "G-1", TaskID: "T-1", Provider: "typesafe", Model: "jev", Input: new(int64(70)), Output: new(int64(23)), EstimatedUSD: &cost},
		{At: at, Purpose: "memory", GoalID: DesignGoal, TaskID: DesignTask, RunID: run, Provider: "codex", Model: "chat", Status: "failed"},
		{At: at, Purpose: "memory", Provider: "local", Model: "zero", Input: new(int64(0)), Output: new(int64(0))},
		{At: at, Purpose: "inherit", RunID: run, Provider: "codex", Model: "own", Input: new(int64(11)), Output: new(int64(4))},
	} {
		if err := s.AddJudgeCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := usageStored(t, s), strings.Join([]string{
		`["response",1,1,"G-1","T-1","implement","codex","acct","m","high","fast","completed",100,40,5,null,null,"hit_5_60",1,80,null]`,
		`["tried",1,1,"G-1","T-1","implement","xai","x1","mx",null,null,null,20,null,null,null,null,null,0,null,null]`,
		`["tried",1,1,"G-1","T-1","implement","xai",null,"mx",null,null,null,null,null,null,null,null,null,0,null,null]`,
		`["refresh",1,1,"G-1","T-1","implement","claude",null,"m",null,null,null,3,null,1,null,null,null,0,null,null]`,
		`["tried",2,1,"G-1","T-1","review","xai","x1","mx",null,null,null,9,null,null,null,null,null,0,null,null]`,
		`["judge",null,null,"G-1","T-1","relevant_files","typesafe",null,"jev",null,null,null,70,null,23,null,null,null,0,null,0.5]`,
		`["judge",1,1,"-1","-1","memory","codex",null,"chat",null,null,"failed",null,null,null,null,null,null,0,null,null]`,
		`["judge",null,null,null,null,"memory","local",null,"zero",null,null,null,0,null,0,null,null,null,0,null,null]`,
		`["judge",1,1,"G-1","T-1","inherit","codex",null,"own",null,null,null,11,null,4,null,null,null,0,null,null]`,
	}, ","); got != want {
		t.Fatalf("usage rows:\n%s\nwant:\n%s", got, want)
	}
	checkJudgeUsageByNulls(t, s, run, at)
}

func checkJudgeUsageByNulls(t *testing.T, s *Store, run int64, at time.Time) {
	ctx := context.Background()
	byGoal, err := s.JudgeUsageBy(ctx, "")
	if err != nil {
		t.Fatalf("JudgeUsageBy all: %v", err)
	}
	if len(byGoal) != 2 || byGoal["G-1"].InputTokens != 81 || byGoal["G-1"].OutputTokens != 27 || byGoal["G-1"].Requests != 2 || byGoal[DesignGoal].Requests != 1 {
		t.Fatalf("JudgeUsageBy all = %+v", byGoal)
	}
	byTask, err := s.JudgeUsageBy(ctx, "G-1")
	if err != nil {
		t.Fatalf("JudgeUsageBy goal: %v", err)
	}
	if len(byTask) != 1 || byTask["T-1"].InputTokens != 81 || byTask["T-1"].OutputTokens != 27 || byTask["T-1"].Requests != 2 {
		t.Fatalf("JudgeUsageBy goal = %+v", byTask)
	}
	for _, tc := range []struct {
		name, query string
		args        []any
	}{
		{"half-null", `INSERT INTO usage(at,kind,goal_id,task_id,stage) VALUES(?,'judge','G-1',NULL,'memory')`, []any{timestamp(at)}},
		{"run-null-goal", `INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage) VALUES(?,'judge',?,?,NULL,NULL,'memory')`, []any{timestamp(at), run, run}},
	} {
		if _, err := s.db.Exec(tc.query, tc.args...); err == nil {
			t.Fatalf("usage CHECK accepted %s", tc.name)
		}
	}
}

func checkChatUsage(t *testing.T) {
	s, path := newExecutionStore(t)
	ctx, at := t.Context(), designAt()
	chat, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	rows, err := s.ChatUsage(ctx, chat)
	designError(t, err, nil)
	if len(rows) != 0 {
		t.Fatal("empty chat", rows)
	}
	_, err = s.ChatUsage(ctx, chat+100)
	designError(t, err, sql.ErrNoRows)
	runs := make([]int64, 5)
	for i := range runs {
		runs[i] = fieldRun(t, s, "design", "", true)
		recordUsage(t, s, runs[i], Usage{Input: (i + 1) * 10, Output: i + 1}, at)
	}
	for i := 1; i <= 2; i++ {
		designError(t, s.AppendEvent(ctx, runs[i], "note", fmt.Sprintf(`{"turn_prior_run":%d}`, runs[i-1]), at), nil)
	}
	designError(t, s.AppendEvent(ctx, runs[3], "note", fmt.Sprintf(`{"continued_from":%d}`, runs[4]), at), nil)
	designError(t, s.AppendEvent(ctx, runs[2], "model_response", `{"Provider":"claude","Model":"refresh","Refresh":true,"Usage":{"CacheWrite5m":3,"CacheWrite1h":4,"Known":{"CacheWrite5m":true,"CacheWrite1h":true}},"Tried":[{"Provider":"codex","Model":"tried"}]}`, at.Add(time.Hour)), nil)
	designError(t, s.AddJudgeCall(ctx, JudgeCall{At: at, RunID: runs[0], Provider: "codex", Model: "judge", Status: "failed"}), nil)
	// An unrelated child owned by this run must not be counted by owner_run.
	_, err = s.db.Exec(`INSERT INTO usage(at,kind,run_id,owner_run,input,goal_id,task_id,stage) VALUES(?,'judge',?,?,999,'','','')`, timestamp(at), fieldRun(t, s, "design", "", true), runs[2])
	designError(t, err, nil)
	for _, turn := range []struct {
		kind, answer, failure string
		run                   any
	}{{"", "answered", "", runs[2]}, {"review", "", "failed", runs[3]}, {"revise", "", DesignTurnStopped, runs[4]}, {"compact", "", "", nil}, {"", "task answer", "", nil}} {
		var answer any
		if turn.answer != "" {
			answer = turn.answer
		}
		_, err := s.db.Exec(`INSERT INTO design_turns(chat_id,text,kind,created_at,answer,error,run_id) VALUES(?,'question',?,?,?,?,?)`, chat, turn.kind, timestamp(at), answer, turn.failure, turn.run)
		designError(t, err, nil)
	}
	checkUnreportedChatJudge(t, s, chat)
	designError(t, s.AddJudgeCall(ctx, JudgeCall{At: at, RunID: runs[0], Provider: "codex", Model: "judge", Input: new(int64(7)), Output: new(int64(2))}), nil)
	statements := wrapWriterWait(t, s, path, nil, nil)
	rows, err = s.ChatUsage(ctx, chat)
	designError(t, err, nil)
	if *statements != 1 || len(rows) != 6 {
		t.Fatalf("statements=%d rows=%+v", *statements, rows)
	}
	checkChatUsageRows(t, rows)
	if rows[0].CreatedAt != timestamp(at) || !strings.Contains(rows[0].Models, "claude/refresh") || !strings.Contains(rows[0].Models, "codex/tried") {
		t.Fatal(rows[0])
	}
	checkChatUsagePlan(t, s, chat)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.ChatUsage(canceled, chat)
	designError(t, err, context.Canceled)
	_, err = s.db.Exec(`DROP TABLE usage`)
	designError(t, err, nil)
	if _, err := s.ChatUsage(ctx, chat); err == nil {
		t.Fatal("query failure hidden")
	}
}

func checkUnreportedChatJudge(t *testing.T, s *Store, chat int64) {
	rows, err := s.ChatUsage(t.Context(), chat)
	designError(t, err, nil)
	if len(rows) != 6 || rows[5].Kind != "judge" || rows[5].Requests != (sql.NullInt64{Int64: 1, Valid: true}) || rows[5].Input.Valid || rows[5].Output.Valid {
		t.Fatalf("unreported judge usage: %+v", rows)
	}
}

func checkChatUsageRows(t *testing.T, rows []ChatUsageRow) {
	for i, want := range []struct {
		kind, state string
		counts      []int64
	}{{"chat", "답함", []int64{5, 60, 0, 7, 6}}, {"review", "실패", []int64{1, 40, 0, -1, 4}}, {"revise", "중단", []int64{1, 50, 0, -1, 5}}, {"compact", "대기", []int64{-1, -1, -1, -1, -1}}, {"chat", "답함", []int64{-1, -1, -1, -1, -1}}, {"judge", "", []int64{2, 7, -1, -1, 2}}} {
		row := rows[i]
		if row.Kind != want.kind || row.State != want.state {
			t.Fatal(i, row)
		}
		got := []sql.NullInt64{row.Requests, row.Input, row.Cached, row.CacheWrite, row.Output}
		for j, value := range want.counts {
			if got[j] != (sql.NullInt64{Int64: max(value, 0), Valid: value >= 0}) {
				t.Fatalf("row %d column %d: %+v want %d", i, j, got[j], value)
			}
		}
	}
}

func checkChatUsagePlan(t *testing.T, s *Store, chat int64) {
	plan := humanQuestionPlan(t, s.db, chatUsageSQL, chat, DesignTurnStopped)
	for _, index := range []string{"events_run_kind (run_id=? AND kind=?)", "usage_run (run_id=?)"} {
		if !strings.Contains(plan, index) {
			t.Fatal(index, plan)
		}
	}
	if strings.Contains(plan, "SCAN e ") || strings.Contains(plan, "SCAN usage") {
		t.Fatal("unbounded history scan", plan)
	}
	t.Log(plan)
}

func usageStored(t *testing.T, s *Store) string {
	return seqRows(t, s, `SELECT json_array(kind,run_id,owner_run,goal_id,task_id,stage,provider,account,model,effort,tier,
	 status,input,cached_input,output,cache_write_5m,cache_write_1h,cache_result,cache_kept,prev_input,estimated_usd)
	 FROM usage ORDER BY id`)
}
