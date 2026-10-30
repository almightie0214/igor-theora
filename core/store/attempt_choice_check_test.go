package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptSplitCheck(t *testing.T) {
	for _, row := range []struct {
		name, children, mutation, alter string
		compare, rejected, fault        bool
	}{
		{name: "valid without finalized advisor"},
		{name: "missing submit identity", alter: "call", rejected: true},
		{name: "different request identity", alter: "request", rejected: true},
		{name: "different stored request body", alter: "body", fault: true},
		{name: "registered child", children: `[{"id":"before","title":"Again","spec":"replace","touches":["core/"]}]`, rejected: true},
		{name: "local cycle", children: strings.Replace(splitChildren, "outside/parked", "a", 1), rejected: true},
		{name: "cross Goal cycle", mutation: `INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES('outside','g','a','parked')`, rejected: true},
		{name: "comparison", compare: true, rejected: true},
		{name: "review started", mutation: `INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at) VALUES('g','goal-review',0,0,'goal_review','running','2026-01-01T00:00:00Z')`, rejected: true},
		{name: "invalid child type", children: `[{"id":42}]`, rejected: true},
		{name: "supplied review", children: `[{"id":"goal-review"}]`, rejected: true},
		{name: "definition changed", mutation: `UPDATE tasks SET spec='changed' WHERE goal_id='g' AND id='a'`, fault: true},
		{name: "generation changed", mutation: `UPDATE tasks SET command_generation=command_generation+1 WHERE goal_id='g' AND id='a'`, fault: true},
		{name: "stopped", mutation: `UPDATE tasks SET execution_selected=0 WHERE goal_id='g' AND id='a'`, fault: true},
		{name: "paused", mutation: `UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g' AND id='a'`, fault: true},
		{name: "task insert error", mutation: `CREATE TRIGGER deny_split BEFORE INSERT ON tasks WHEN NEW.id='small' BEGIN SELECT RAISE(ABORT,'task is already registered'); END`, fault: true},
		{name: "selection error", mutation: `CREATE TRIGGER deny_split BEFORE UPDATE OF execution_selected ON tasks WHEN NEW.id='small' BEGIN SELECT RAISE(ABORT,'selection failed'); END`, fault: true},
		{name: "generation write error", mutation: `CREATE TRIGGER deny_split BEFORE UPDATE OF command_generation ON run_control BEGIN SELECT RAISE(ABORT,'generation failed'); END`, fault: true},
		{name: "application note error", mutation: `CREATE TRIGGER deny_split BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.attempt_applied')='object' BEGIN SELECT RAISE(ABORT,'note failed'); END`, fault: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, ref := newSplitStore(t, filepath.Join(t.TempDir(), "check.sqlite3"), true)
			if row.compare {
				if _, err := s.db.Exec(`UPDATE tasks SET compare='fixed arm' WHERE goal_id='g' AND id='a'`); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			source := newAttemptSource(t, s, ref, Run{Stage: "capture"}, "failed", graph.EmptyCandidate, "{}")
			event, err := s.RecordAttemptAdvice(ctx, ref, source, designAt())
			if err != nil {
				t.Fatal(err)
			}
			children := row.children
			if children == "" {
				children = splitChildren
			}
			value := advisorValue{RequestID: event.Seq, Verdict: "split", CallID: "actual-submit", Reason: "smaller prerequisites", Instruction: "retain outcome",
				Split: json.RawMessage(`{"tasks":` + children + `,"integration_spec":"Integrate and keep original tests."}`)}
			body := event.Payload
			switch row.alter {
			case "call":
				value.CallID = ""
			case "request":
				value.RequestID++
			case "body":
				body += " "
			}
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if row.mutation != "" {
				if _, err := s.db.Exec(row.mutation); err != nil {
					t.Fatal(err)
				}
			}
			before := executionCommandSnapshot(t, s)
			for range 2 {
				notice, err := s.CheckAttemptSplit(ctx, ref, source, body, string(data), designAt())
				if (err != nil) != row.fault || (notice != "") != row.rejected {
					t.Fatalf("notice=%q error=%v; want rejected=%v fault=%v", notice, err, row.rejected, row.fault)
				}
				if before != executionCommandSnapshot(t, s) {
					t.Fatal("check retained split, choice, or execution changes")
				}
			}
		})
	}
}
