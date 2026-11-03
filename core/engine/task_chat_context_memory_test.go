package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"testing/synctest"
)

func checkTaskContextMemory(t *testing.T) { synctest.Test(t, bubblecheckTaskContextMemory) }

func bubblecheckTaskContextMemory(t *testing.T) {
	f, chat, parent := newTaskContext(t)
	prior := queueDesign(t, f, chat, "prior user input")
	completeChatInput(t, f, prior, "normal designer answer", false)
	seq := addTaskContextQuestion(t, f, chat, parent)
	f.write(".theora/assistant/memory/MEMORY.md", "- [Topic](topic.md) — topic description\n")
	f.write(".theora/assistant/memory/topic.md", "topic description\nselected memory")
	judge := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		return map[string]float64{"topic.md": 0.9}, nil
	}}
	f.e.deps.Judge = judge
	turn := queueDesign(t, f, chat, "current user request")
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "memory answer"), nil
	})
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	assertTaskContextMaterial(t, requestText(req), seq)
	if judge.calls != 1 || strings.Contains(judge.state, taskContextBody) {
		t.Fatal("question material became the previous designer answer", judge.calls, judge.state)
	}
	requireText(t, judge.state, "current user request", "normal designer answer")
	if row := readDesignTurn(t, f, turn); row.Answer != "memory answer" || row.Error != "" {
		t.Fatal(row)
	}
}
