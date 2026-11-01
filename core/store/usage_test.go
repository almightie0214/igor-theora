package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// One model or judge call is one usage row; each check reads the stored columns as JSON so
// NULL stays distinct from zero.
func TestUsageRows(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(t *testing.T)
	}{
		{"response and tried", checkUsageResponseRows},
		{"refresh", checkUsageRefreshRow},
		{"providertried note", checkUsageTriedNoteRow},
		{"log only", checkUsageLogOnly},
		{"judge", checkUsageJudgeRow},
		{"lane owner", checkUsageLaneOwner},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func usageStored(t *testing.T, s *Store) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT json_array(kind,run_id,owner_run,goal_id,task_id,stage,
	 provider,account,model,effort,tier,status,input,cached_input,output,cache_write_5m,cache_write_1h,
	 cache_result,cache_kept,prev_input,estimated_usd) FROM usage ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var stored []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return stored
}

func checkUsageRows(t *testing.T, s *Store, want []string) {
	t.Helper()
	if got := usageStored(t, s); !reflect.DeepEqual(got, want) {
		t.Fatalf("usage rows:\n%v\nwant:\n%v", got, want)
	}
}

func checkUsageResponseRows(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"Provider":"codex","Model":"m","Account":"acct","Effort":"high","ServiceTier":"fast","Status":"completed",
	 "Usage":{"Input":100,"CachedInput":40,"Output":5,"Known":{"Input":true,"CachedInput":true,"Output":true}},
	 "Tried":[{"Provider":"xai","Model":"mx","Account":"x1","ErrorCode":"limit","Usage":{"Input":20,"Known":{"Input":true}}},
	          {"Provider":"xai","Model":"mx","Usage":{"Input":7}}],
	 "Cache":{"Result":"hit_5_60","PrevInput":80,"PrevInputKnown":true,"Kept":true}}`
	if err := s.AppendEvent(ctx, id, "model_response", payload, at); err != nil {
		t.Fatal(err)
	}
	checkUsageRows(t, s, []string{
		`["response",1,1,"g","a","implement","codex","acct","m","high","fast","completed",100,40,5,null,null,"hit_5_60",1,80,null]`,
		`["tried",1,1,"g","a","implement","xai","x1","mx",null,null,null,20,null,null,null,null,null,0,null,null]`,
		`["tried",1,1,"g","a","implement","xai",null,"mx",null,null,null,null,null,null,null,null,null,0,null,null]`,
	})
}

func checkUsageRefreshRow(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "review", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"Provider":"claude","Model":"m","Refresh":true,"Usage":{"Input":3,"Output":1,"Known":{"Input":true,"Output":true}},
	 "Cache":{"Add":{"ka_reads":1}}}`
	if err := s.AppendEvent(ctx, id, "model_response", payload, at); err != nil {
		t.Fatal(err)
	}
	checkUsageRows(t, s, []string{
		`["refresh",1,1,"g","a","review","claude",null,"m",null,null,null,3,null,1,null,null,null,0,null,null]`,
	})
}

func checkUsageTriedNoteRow(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	note := `{"provider_tried":[{"Provider":"xai","Model":"mx","Account":"x1","Usage":{"Input":9,"Known":{"Input":true}}}]}`
	if err := s.AppendEvent(ctx, id, "note", note, at); err != nil {
		t.Fatal(err)
	}
	checkUsageRows(t, s, []string{
		`["tried",1,1,"g","a","implement","xai","x1","mx",null,null,null,9,null,null,null,null,null,0,null,null]`,
	})
}

func checkUsageLogOnly(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []struct{ kind, payload string }{
		{"model_request", `{"Provider":"codex","Model":"m"}`},
		{"note", `{"other":"not usage"}`},
		{"note", `{"provider_tried":[]}`},
	} {
		if err := s.AppendEvent(ctx, id, event.kind, event.payload, at); err != nil {
			t.Fatal(err)
		}
	}
	checkUsageRows(t, s, nil)
}

func checkUsageJudgeRow(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	cost := .5
	for _, call := range []JudgeCall{
		{At: at, Purpose: "relevant_files", GoalID: "g", TaskID: "a", Provider: "typesafe", Model: "jev", Input: 70, Output: 23, EstimatedUSD: &cost},
		{At: at, Purpose: "memory", GoalID: DesignGoal, TaskID: DesignTask, Provider: "codex", Model: "chat", Input: 4, Output: 1, Status: "failed"},
	} {
		if err := s.AddJudgeCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	checkUsageRows(t, s, []string{
		`["judge",null,null,"g","a","relevant_files","typesafe",null,"jev",null,null,null,70,null,23,null,null,null,0,null,0.5]`,
		`["judge",null,null,"theora-designer","designer","memory","codex",null,"chat",null,null,"failed",4,null,1,null,null,null,0,null,null]`,
	})
}

func checkUsageLaneOwner(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)
	root, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 2, Stage: "implement", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	lane, err := s.StartRun(ctx, Run{GoalID: LanesGoal, TaskID: LanesTask, ParentRun: root, Attempt: 1, Round: 2, Stage: "review", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, lane, "model_response", `{"Provider":"codex","Model":"m","Usage":{"Input":5,"Known":{"Input":true}}}`, at); err != nil {
		t.Fatal(err)
	}
	checkUsageRows(t, s, []string{
		`["response",2,1,"g","a","review","codex",null,"m",null,null,null,5,null,null,null,null,null,0,null,null]`,
	})
}
