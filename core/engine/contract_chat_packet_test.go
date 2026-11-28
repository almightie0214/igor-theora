package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestChatPacket(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	t.Run("context", checkChatPacket)
	t.Run("goal room", checkGoalRoomPacket)
	t.Run("late Goal question", checkLateGoalQuestion)
	t.Run("Goal room restart reads", checkGoalRoomRestartReads)
	t.Run("new-chat", checkChatNewChatPacket)
	t.Run("base unavailable", checkChatBaseUnavailable)
}

func checkChatPacket(t *testing.T) { synctest.Test(t, bubblecheckChatPacket) }

func bubblecheckChatPacket(t *testing.T) {

	f := newDesignFixture(t, nil) // No assistant key: defaults still run a chat.
	chat, err := f.db.AddDesignChat(f.ctx, "unrestricted", []string{f.dir}, f.clock.Now())
	designOK(t, err)
	first := queueDesign(t, f, chat, "earlier user")
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.AppendEvent(f.ctx, run, "tool_result", `{"output":"PRIVATE-TOOL"}`, f.clock.Now()))
	designOK(t, f.db.AnswerDesignTurn(f.ctx, first.ID, run, "earlier answer", store.DesignTurnMeta{Notice: "PRIVATE-NOTICE"}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "{}", f.clock.Now()))
	// An unselected draft belongs to completed history, not the next input.
	openDraft, _, err := seedIdleDesignDraft(t, f, chat, "", []byte(`{"title":"open","spec":"packet draft","design":"BODY-open","tasks":[{"title":"open task","spec":"open spec","touches":["core/open.go"]}]}`))
	designOK(t, err)
	if openDraft != "D-1" {
		t.Fatalf("open draft id = %q, want D-1", openDraft)
	}
	registerContextDraft(t, f, chat, map[string]any{"title": "registered", "spec": "packet draft", "design": "BODY-registered", "tasks": []any{map[string]any{"title": "registered task", "spec": "registered spec", "touches": []string{"core/reg.go"}}}})
	f.write(".theora/assistant/memory/MEMORY.md", "memory index")
	f.write("uncommitted.txt", "change")
	next := queueDesign(t, f, chat, "current user")
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "done"})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	if len(req.Items) != 1 || readDesignTurn(t, f, next).Answer != "done" {
		t.Fatal(req.Items)
	}
	text := req.Items[0].Text
	chatRow, _, err := f.db.DesignChat(f.ctx, chat)
	designOK(t, err)
	chatText, turnText, ok := strings.Cut(text, "\n# Turn\n")
	if !ok || strings.Contains(chatText, "지금:") || strings.Count(turnText, "지금:") != 1 || !strings.HasPrefix(text, "# Chat\n"+fmt.Sprint(chat)+" — "+chatRow.Title+"\n") {
		t.Fatal("chat identity is stable; current time belongs only to Turn", text)
	}
	last := -1
	for _, heading := range []string{"# Chat\n", "# Conversation\n", "# Draft\n", "# Goals\n", "# Memory\n", "# Turn\n"} {
		at := strings.Index(text, heading)
		if at <= last {
			t.Fatal("packet order", heading, text)
		}
		last = at
	}
	requireText(t, text, "네 이름: Theora\n", "earlier user", "Theora: earlier answer\n", "## D-1 revision 1", "BODY-open", "memory index", "모드: unrestricted", "지정 폴더: "+f.dir+"\n", "메모리 폴더: ", "## Base: "+f.head()[:12]+", 미커밋 변경 1건", "## Message\ncurrent user")
	for _, private := range []string{"PRIVATE-TOOL", "PRIVATE-NOTICE", "BODY-registered"} {
		if strings.Contains(text, private) {
			t.Fatal("excluded content entered packet", private, text)
		}
	}
}

func checkChatNewChatPacket(t *testing.T) { synctest.Test(t, bubblecheckChatNewChatPacket) }

func bubblecheckChatNewChatPacket(t *testing.T) {
	f := newDesignFixture(t, nil)
	origin, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{
		Text: "original task", RequestID: "origin", AcceptsChoices: true,
		Model: `{"provider":"codex","model":"designer","context_tokens":166667}`,
	}, f.clock.Now())
	designOK(t, err)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	card := []byte(`{"questions":[{"title":"어디서 할까요","recommended":"new-chat","options":[{"id":"new-chat","label":"새 대화로"},{"id":"stay","label":"여기서"}]},{"title":"나머지는 어떻게 할까요","recommended":"continue","options":[{"id":"continue","label":"계속 진행"},{"id":"wait","label":"기다리기"}]}]}`)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, origin.ID, run, "PLAN-BODY", store.DesignTurnMeta{Decision: card}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "{}", f.clock.Now()))
	answer, err := f.db.AnswerDesignChoice(f.ctx, origin.ChatID, origin.ID, []store.DesignAnswer{{OptionID: "new-chat"}, {OptionID: "continue"}}, store.DesignTurnInput{RequestID: "choice", Model: origin.Model}, f.clock.Now())
	designOK(t, err)
	pending, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(pending) == 0 || pending[0].ChatID != origin.ChatID || pending[0].ID != answer.ID {
		t.Fatal("original chat answer is not pending", pending)
	}
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "continued plan"})), nil
	})
	f.tick()
	if f.e.designers[origin.ChatID] == nil {
		t.Fatal("original chat run did not start", f.log.String())
	}
	finishDesigner(t, f)
	row := readDesignTurn(t, f, pending[0])
	if row.Answer != "continued plan" || row.Error != "" || row.RunID == 0 || row.RunID == run {
		t.Fatal("original chat answer did not run", row, f.log.String())
	}
	req := awaitSignal(t, f.waitCtx, requests)
	_, message, ok := strings.Cut(req.Items[0].Text, "\n## Message\n")
	if !ok {
		t.Fatal("Message missing", req.Items)
	}
	requireText(t, message, "어디서 할까요: 새 대화로\n나머지는 어떻게 할까요: 계속 진행")
	chats, err := f.db.DesignChats(f.ctx)
	designOK(t, err)
	if len(chats) != 1 || chats[0].ID != origin.ChatID {
		t.Fatal("choice answer created another chat", chats)
	}
}

type chatBaseGit struct{ Git }

func (g chatBaseGit) Local(context.Context, string, ...string) (string, error) {
	return "", errors.New("checkout status unavailable")
}

func checkChatBaseUnavailable(t *testing.T) { synctest.Test(t, bubblecheckChatBaseUnavailable) }

func bubblecheckChatBaseUnavailable(t *testing.T) {

	f := newDesignFixture(t, nil)
	f.e.deps.Git = chatBaseGit{f.deps.Git}
	turn := queueDesign(t, f, 0, "continue despite git read error")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "## Base: 확인 실패 (checkout status unavailable)")
		return response(toolCall("reply", map[string]any{"text": "done without base"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "done without base" || row.Error != "" {
		t.Fatal(row)
	}
}

func TestDesignNoWorktree(t *testing.T) { synctest.Test(t, bubbleTestDesignNoWorktree) }

func bubbleTestDesignNoWorktree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "design request")
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "design answer"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "design answer" {
		t.Fatal(row)
	}
	if trees, err := designWorktrees(f.dir); err != nil || len(trees) != 0 || len(f.calls("AddWorktree")) != 0 {
		t.Fatal(trees, err, f.calls("AddWorktree"))
	}
}

func caseChatReviewCheckout(t *testing.T) { synctest.Test(t, bubblecaseChatReviewCheckout) }

func bubblecaseChatReviewCheckout(t *testing.T) {

	f := newDesignFixture(t, nil)
	cwd, err := os.Getwd()
	designOK(t, err)
	if cwd == f.dir {
		t.Fatal("test needs a checkout distinct from the process directory")
	}
	f.write("review-context.txt", "project checkout content")
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Draft: "D-1", Revision: 1})
	requests := make(chan codex.Request, 2)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 0 {
			return response(toolCall("read_file", map[string]any{"path": "review-context.txt"})), nil
		}
		return designReviewResponse(), nil
	})
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	next := awaitSignal(t, f.waitCtx, requests)
	requireText(t, briefJSON(next.Items), "project checkout content")
	row := readDesignTurn(t, f, turn)
	if row.Answer == "" || row.Error != "" || f.provider.count("/reviewer") != 2 {
		t.Fatal(row)
	}
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	designOK(t, err)
	for _, run := range runs {
		if run.Worktree != "" {
			t.Fatal("review created a worktree", run)
		}
	}
}

func caseChatReviewRestart(t *testing.T) { synctest.Test(t, bubblecaseChatReviewRestart) }

func bubblecaseChatReviewRestart(t *testing.T) {

	f := newDesignFixture(t, nil)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Draft: "D-1", Revision: 1})
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, claimDesignTurn(t, f, turn.ID, run))
	reopenDesignQueue(t, f)
	f.provider.set("/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return designReviewResponse(), nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.RunID == run || row.Answer == "" || row.Error != "" || f.provider.count("/reviewer") != 1 {
		t.Fatal("review was not rerun", row)
	}
}
