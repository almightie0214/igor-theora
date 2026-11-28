package engine

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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
		id := graph.TaskID(i + 1)
		tasks[i] = graph.Task{ID: id, Touches: []string{fmt.Sprintf("job-%02d.txt", i)}}
	}
	f := newDesignFixture(t, tasks, "goals", "tasks", "human_questions")
	executionSQL(t, f, `UPDATE goals SET summary='Goal room summary' WHERE id='G-1'`)
	for i := range 40 {
		title := fmt.Sprintf("recent-%02d", i)
		designOK(t, f.db.AddGoal(f.ctx, graph.Goal{Title: title, Spec: "Newer Goal"}, nil, nil))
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
	requireText(t, block, "G-1 (Fixture)", "summary: Goal room summary", "열린 Task 질문 (현재 정본):")
	for i, task := range tasks {
		requireText(t, block, fmt.Sprintf("Task G-1/%s running", task.ID), fmt.Sprintf("Task G-1/%s · 질문 seq %d\n", task.ID, questions[i]), "Decide for "+task.ID)
	}
	_, recent, _ := strings.Cut(packet, "\n# Goals\n")
	if strings.Contains(recent, "G-1 (Fixture)") || strings.Count(recent, " (recent-") != 40 {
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
	return prepareGoalRoomPacketQuestion(t, f, task)()
}

func prepareGoalRoomPacketQuestion(t *testing.T, f *fixture, task string) func() (int64, int64) {
	t.Helper()
	_, a := seedTaskImplementRun(t, f, task)
	event, err := f.db.RecordDecisionQuestion(f.ctx, a.runID, task, "Which outcome?", "", 0, f.clock.Now())
	designOK(t, err)
	child, err := f.db.StartAdvisor(f.ctx, a.runID, event.Seq, "question", event.Payload, f.clock.Now())
	designOK(t, err)
	need := "Decide for " + task
	result := fmt.Sprintf(`{"request_id":%d,"verdict":"human","category":"outcome","need":%q,"reason":"User choice","recommendation":"Continue"}`, event.Seq, need)
	return func() (int64, int64) {
		seq, chat, err := f.db.FinishTaskAdvisor(f.ctx, child.ID, "succeeded", "", result, f.clock.Now(), taskContextModel, "sandbox", need)
		designOK(t, err)
		return seq, chat
	}
}

func goalRoomProviderPacket(t *testing.T, f *fixture) string {
	t.Helper()
	requests := captureGoalRoomPacket(f)
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	return req.Items[len(req.Items)-1].Text
}

func captureGoalRoomPacket(f *fixture) <-chan codex.Request {
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "packet read"), nil
	})
	return requests
}

func checkLateGoalQuestion(t *testing.T) {
	for _, mode := range []string{"fresh", "continue", "restart"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { lateGoalQuestion(t, mode) }))
	}
}

func lateGoalQuestion(t *testing.T, mode string) {
	f := newDesignFixture(t, oneTask())
	publish := prepareGoalRoomPacketQuestion(t, f, "T-1")
	turn := queueGoalRoomPacket(t, f, f.goalID)
	if mode == "continue" {
		goalRoomProviderPacket(t, f)
		turn = queueDesign(t, f, turn.ChatID, "What is open now?")
	} else if mode == "restart" {
		interruptGoalRoomPacket(t, f, turn)
	}
	entered, posted := make(chan struct{}), make(chan struct{})
	wait := func(ctx context.Context) error {
		close(entered)
		select {
		case <-posted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	kind := "task_question"
	if mode == "restart" {
		// The recovery preamble reads Git after taking its chat snapshot.
		f.e.deps.Git = goalRoomPacketGit{Git: f.deps.Git, beforeStatus: wait}
		kind = "continued"
	} else {
		// Memory ranking comes after the chat snapshot and before reading live questions.
		f.write(".theora/assistant/memory/MEMORY.md", "- [Note](note.md) — Context\n")
		f.e.deps.Judge = &testJudge{run: func(ctx context.Context, _ []codex.JudgeQuestion) (map[string]float64, error) {
			return map[string]float64{"note.md": 0}, wait(ctx)
		}}
	}
	requests := captureGoalRoomPacket(f)
	designOK(t, f.e.startDesigner(f.ctx))
	awaitSignal(t, f.waitCtx, entered)
	seq, chat := publish()
	close(posted)
	finishDesigner(t, f)
	if chat != turn.ChatID {
		t.Fatal("question was not posted in the active Goal room", seq, chat, turn)
	}
	req := awaitSignal(t, f.waitCtx, requests)
	text := req.Items[len(req.Items)-1].Text
	heading := map[string]string{"fresh": "# Chat\n", "continue": "# Turn\n", "restart": "# Restart\n"}[mode]
	if !strings.HasPrefix(text, heading) {
		t.Fatal("did not exercise the requested packet path", text)
	}
	block := goalRoomPacketBlock(t, text)
	assertLateGoalQuestionBody(t, block, seq)
	row := readDesignTurn(t, f, turn)
	if row.Answer != "packet read" || row.Error != "" {
		t.Fatal("late-question turn failed", row)
	}
	assertTaskContextTaint(t, f, row, kind)
}

func assertLateGoalQuestionBody(t *testing.T, block string, seq int64) {
	t.Helper()
	requireText(t, block, fmt.Sprintf("다른 agent 자료 · Task G-1/T-1 · 질문 seq %d\n", seq), "```\nDecide for T-1\n```\n")
}

type goalRoomPacketGit struct {
	Git
	beforeStatus func(context.Context) error
}

func (g goalRoomPacketGit) Local(ctx context.Context, dir string, argv ...string) (string, error) {
	if len(argv) != 0 && argv[0] == "status" {
		if err := g.beforeStatus(ctx); err != nil {
			return "", err
		}
	}
	return g.Git.Local(ctx, dir, argv...)
}

func checkGoalRoomRestartReads(t *testing.T) {
	t.Run("unlinked", fixtureBubble(func(t *testing.T) { goalRoomRestartReads(t, 1, false) }))
	var baseline map[string]int64
	for _, count := range []int{1, 10} {
		t.Run(fmt.Sprintf("%d Tasks", count), fixtureBubble(func(t *testing.T) {
			got := goalRoomRestartReads(t, count, true)
			if count == 1 {
				baseline = got
			} else if !maps.Equal(got, baseline) {
				t.Fatalf("restart reads increased with Task count: one %v, ten %v", baseline, got)
			}
		}))
	}
}

func goalRoomRestartReads(t *testing.T, count int, linked bool) map[string]int64 {
	tasks := make([]graph.Task, count)
	for i := range tasks {
		id := graph.TaskID(i + 1)
		tasks[i] = graph.Task{ID: id, Touches: []string{fmt.Sprintf("t%d.txt", i+1)}}
	}
	f := newDesignFixture(t, tasks, "goals", "unrelated", "tasks", "human_questions")
	executionSQL(t, f, `UPDATE goals SET summary='Recovery summary' WHERE id='G-1'`)
	designOK(t, f.db.AddGoal(f.ctx, graph.Goal{Title: "Other Goal", Spec: "Not part of this chat"}, nil, nil))
	var seq int64
	var turn store.DesignTurn
	if linked {
		var chat int64
		seq, chat = seedGoalRoomPacketQuestion(t, f, "T-1")
		turn = queueDesign(t, f, chat, "Resume in Goal room")
	} else {
		turn = queueDesign(t, f, 0, "Resume in ordinary chat")
	}
	interruptGoalRoomPacket(t, f, turn)
	read := installReadCounters(t, f, "goals", "tasks", "human_questions")
	// The unrelated-row probe runs only if the SQL evaluates that row, not for an indexed read of G-1.
	executionSQL(t, f, "DROP VIEW goals; CREATE VIEW goals AS SELECT * FROM x_goals WHERE (SELECT "+readCounterName(f, "goals")+"())=1 AND CASE WHEN id='G-2' THEN (SELECT "+readCounterName(f, "unrelated")+"())=1 ELSE 1 END")
	text := goalRoomProviderPacket(t, f)
	reads := read()
	reads["unrelated"] = f.readCounts["unrelated"].Swap(0)
	t.Logf("restart packet reads: %v", reads)
	if !strings.HasPrefix(text, "# Restart\n") || reads["unrelated"] != 0 || strings.Contains(text, "## Goals\n") {
		t.Fatalf("recovery must not build the recent list: reads %v\n%s", reads, text)
	}
	if linked {
		block := goalRoomPacketBlock(t, text)
		requireText(t, block, "G-1 (Fixture)", "summary: Recovery summary", "Task G-1/T-1 running")
		assertLateGoalQuestionBody(t, block, seq)
		if reads["goals"] == 0 || reads["tasks"] == 0 || reads["human_questions"] == 0 {
			t.Fatal("linked restart did not read Goal context", reads)
		}
	} else if reads["goals"] != 0 || reads["human_questions"] != 0 || strings.Contains(text, "## Goal room\n") {
		t.Fatalf("unlinked recovery loaded Goal context: reads %v\n%s", reads, text)
	}
	return reads
}

func queueGoalRoomPacket(t *testing.T, f *fixture, goal string) store.DesignTurn {
	t.Helper()
	turn, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{GoalID: goal, Text: "Goal status?", RequestID: "goal-packet", Model: taskContextModel}, f.clock.Now())
	designOK(t, err)
	return turn.DesignTurn
}

func interruptGoalRoomPacket(t *testing.T, f *fixture, turn store.DesignTurn) {
	t.Helper()
	entered := make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	designOK(t, f.e.startDesigner(f.ctx))
	awaitSignal(t, f.waitCtx, entered)
	f.e.designers[turn.ChatID].cancel()
	finishDesigner(t, f)
	reopenDesignQueue(t, f)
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
	requireText(t, block, fmt.Sprintf("Task G-1/T-1 · 질문 seq %d\n", open), taskContextBody)
	if strings.Contains(block, fmt.Sprintf("질문 seq %d\n", answered)) {
		t.Fatal("answered question remains in the open list", block)
	}
}
