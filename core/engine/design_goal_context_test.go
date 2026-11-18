package engine

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkGoalRoomPacket(t *testing.T) {
	var baseline map[string]int64
	for _, count := range []int{1, 10} {
		t.Run(fmt.Sprintf("%d Tasks", count), fixtureBubble(func(t *testing.T) {
			reads := goalRoomPacketFixture(t, count)
			t.Logf("Goal room packet reads: %v", reads)
			if count == 1 {
				baseline = reads
			} else if !maps.Equal(reads, baseline) {
				t.Errorf("reads increased with Task count: one %v, ten %v", baseline, reads)
			}
		}))
	}
}

func goalRoomPacketFixture(t *testing.T, count int) map[string]int64 {
	tasks := make([]graph.Task, count)
	for i := range tasks {
		id := fmt.Sprintf("job-%02d", i)
		tasks[i] = graph.Task{ID: id, Touches: []string{id + ".txt"}}
	}
	f := newDesignFixture(t, tasks, "goals", "tasks", "human_questions")
	executionSQL(t, f, `UPDATE goals SET summary='Goal room summary' WHERE id='g1'`)
	for i := range 40 {
		id := fmt.Sprintf("recent-%02d", i)
		designOK(t, f.db.AddGoal(f.ctx, graph.Goal{ID: id, Title: id, Spec: "Newer Goal"}, nil, nil))
	}
	questions := make([]int64, 0, count)
	var chat int64
	for _, task := range tasks {
		seq, room := seedGoalRoomPacketQuestion(t, f, task.ID)
		questions = append(questions, seq)
		chat = room
	}
	linked := queueDesign(t, f, chat, "What needs an answer?")
	read := installReadCounters(t, f, "goals", "tasks", "human_questions")
	packet := goalRoomProviderPacket(t, f)
	reads := read()
	for _, table := range []string{"goals", "tasks", "human_questions"} {
		if reads[table] <= 0 {
			t.Fatalf("reads did not observe %s: %v", table, reads)
		}
	}
	if row := readDesignTurn(t, f, linked); row.Answer != "packet read" || row.Error != "" {
		t.Fatal("linked turn failed", row)
	}
	block := goalRoomPacketBlock(t, packet)
	requireText(t, block, "g1 (Fixture)", "summary: Goal room summary", "열린 Task 질문 (현재 정본):")
	for i, task := range tasks {
		requireText(t, block, fmt.Sprintf("Task g1/%s running", task.ID), fmt.Sprintf("Task g1/%s · 질문 seq %d\n", task.ID, questions[i]), "Decide for "+task.ID)
	}
	_, recent, _ := strings.Cut(packet, "\n# Goals\n")
	if strings.Contains(recent, "g1 (Fixture)") || strings.Count(recent, " (recent-") != 40 {
		t.Fatal("the linked Goal must not expand or replace the recent 40", recent)
	}
	queueDesign(t, f, 0, "Ordinary unlinked turn")
	read()
	ordinary := goalRoomProviderPacket(t, f)
	if strings.Contains(ordinary, "# Goal room\n") || strings.Contains(ordinary, "Goal room summary") || read()["human_questions"] != 0 {
		t.Fatal("unlinked chat read or included Goal room context", ordinary)
	}
	return reads
}

func seedGoalRoomPacketQuestion(t *testing.T, f *fixture, task string) (int64, int64) {
	t.Helper()
	_, a := seedTaskImplementRun(t, f, task)
	event, err := f.db.RecordDecisionQuestion(f.ctx, a.runID, task, "Which outcome?", "", 0, f.clock.Now())
	designOK(t, err)
	child, err := f.db.StartAdvisor(f.ctx, a.runID, event.Seq, "question", event.Payload, f.clock.Now())
	designOK(t, err)
	need := "Decide for " + task
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","category":"outcome","need":%q,"reason":"User choice","recommendation":"Continue"}`, event.Seq, need)
	seq, chat, err := f.db.FinishTaskAdvisor(f.ctx, child.ID, "succeeded", "", result, f.clock.Now(), taskContextModel, "sandbox", need)
	designOK(t, err)
	return seq, chat
}

func goalRoomProviderPacket(t *testing.T, f *fixture) string {
	t.Helper()
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "packet read"), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	return requestText(awaitSignal(t, f.waitCtx, requests))
}

func goalRoomPacketBlock(t *testing.T, text string) string {
	t.Helper()
	body, _, _ := strings.Cut(text, " Goals\n")
	_, block, ok := strings.Cut(body, " Goal room\n")
	if !ok {
		t.Fatal("Goal room block missing from designer packet", text)
	}
	return block
}

func assertGoalRoomOpenQuestions(t *testing.T, text string, answered, open int64) {
	t.Helper()
	block := goalRoomPacketBlock(t, text)
	requireText(t, block, fmt.Sprintf("Task g1/t1 · 질문 seq %d\n", open), taskContextBody)
	if strings.Contains(block, fmt.Sprintf("질문 seq %d\n", answered)) {
		t.Fatal("answered question remains in the open list", block)
	}
}
