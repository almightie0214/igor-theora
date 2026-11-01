package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// One model or judge call is one usage row; stored columns are compared so a NULL stays
// distinct from zero.
func TestUsageRows(t *testing.T) {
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
		{At: at, Purpose: "relevant_files", GoalID: "g", TaskID: "a", Provider: "typesafe", Model: "jev", Input: 70, Output: 23, EstimatedUSD: &cost},
		{At: at, Purpose: "memory", GoalID: DesignGoal, TaskID: DesignTask, RunID: run, Provider: "codex", Model: "chat", Status: "failed"},
	} {
		if err := s.AddJudgeCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := usageStored(t, s), strings.Join([]string{
		`["response",1,1,"g","a","implement","codex","acct","m","high","fast","completed",100,40,5,null,null,"hit_5_60",1,80,null]`,
		`["tried",1,1,"g","a","implement","xai","x1","mx",null,null,null,20,null,null,null,null,null,0,null,null]`,
		`["tried",1,1,"g","a","implement","xai",null,"mx",null,null,null,null,null,null,null,null,null,0,null,null]`,
		`["refresh",1,1,"g","a","implement","claude",null,"m",null,null,null,3,null,1,null,null,null,0,null,null]`,
		`["tried",2,1,"g","a","review","xai","x1","mx",null,null,null,9,null,null,null,null,null,0,null,null]`,
		`["judge",null,null,"g","a","relevant_files","typesafe",null,"jev",null,null,null,70,null,23,null,null,null,0,null,0.5]`,
		`["judge",1,1,"theora-designer","designer","memory","codex",null,"chat",null,null,"failed",0,null,0,null,null,null,0,null,null]`,
	}, ","); got != want {
		t.Fatalf("usage rows:\n%s\nwant:\n%s", got, want)
	}
}

func usageStored(t *testing.T, s *Store) string {
	return seqRows(t, s, `SELECT json_array(kind,run_id,owner_run,goal_id,task_id,stage,provider,account,model,effort,tier,
	 status,input,cached_input,output,cache_write_5m,cache_write_1h,cache_result,cache_kept,prev_input,estimated_usd)
	 FROM usage ORDER BY id`)
}
