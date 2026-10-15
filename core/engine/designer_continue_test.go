package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func designEvent(t *testing.T, f *fixture, id int64, kind string, value any) {
	if err := f.db.AppendEvent(f.ctx, id, kind, briefJSON(value), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func seedDesignPrior(t *testing.T, f *fixture, line, base string, items []codex.Item, delta bool) store.DesignTurn {
	turn := queueDesign(t, f, 0, "previous user")
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: 1, BaseCommit: base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if items != nil {
		designEvent(t, f, id, agent.ModelRequest, codex.Request{Items: items})
		designEvent(t, f, id, agent.ModelResponse, codex.Response{Provider: "codex", Model: "old-model", Account: "2", Status: "completed", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "previous answer"}}})
	}
	if delta {
		designEvent(t, f, id, agent.ModelRequest, codex.Request{Instructions: agent.CheckpointInstructions, Items: []codex.Item{{Kind: "message", Role: "user", Text: "summary"}}})
		designEvent(t, f, id, agent.ModelResponse, codex.Response{Provider: "claude", Model: "delta", Status: "completed"})
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if line == "" {
		err = f.db.AnswerDesignTurn(f.ctx, turn.ID, id, "previous answer", store.DesignTurnMeta{}, f.clock.Now())
	} else {
		err = f.db.FailDesignTurn(f.ctx, turn.ID, id, line, store.DesignTurnMeta{})
	}
	if err != nil {
		t.Fatal(err)
	}
	return readDesignTurn(t, f, turn)
}

func designerRequests(t *testing.T, f *fixture) <-chan codex.Request {
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		r := response(toolCall("reply", map[string]any{"text": "new answer"}))
		r.Provider, r.Model = req.Provider, req.Model
		return r, nil
	})
	return requests
}

func TestDesignerContinuesTurn(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := make(chan codex.Request, 10)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		r := response(toolCall("reply", map[string]any{"text": fmt.Sprintf("answer %d", n)}))
		if n == 0 {
			r = response(toolCall("save_draft", map[string]any{"design": "current draft 原文", "goal": draftGoal("draft")}))
		}
		r.Provider, r.Model = req.Provider, req.Model
		if n == 2 {
			// Over the turn budget if counted. Input high-water only affects
			// the next request, which reply does not need.
			r.Usage = codex.Usage{Input: designTurnTokens + 100, Output: 3}
		}
		return r, nil
	})
	first := queueDesign(t, f, 0, "first")
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	<-requests
	last := <-requests
	chat, _, err := f.db.DesignChat(f.ctx, first.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	second := queueDesign(t, f, first.ChatID, "continue 原文")
	f.tick()
	finishDesigner(t, f)
	next := <-requests
	if len(next.Items) <= len(last.Items) || briefJSON(next.Items[:len(last.Items)]) != briefJSON(last.Items) || next.CacheKey != last.CacheKey {
		t.Fatalf("continuation lost request prefix or cache key: lengths %d/%d, keys %q/%q, logs=%s", len(next.Items), len(last.Items), next.CacheKey, last.CacheKey, f.log.String())
	}
	if next.Items[len(last.Items)].Name != "reply" || next.Items[len(last.Items)+1].Kind != "function_call_output" || next.Items[len(last.Items)+1].CallID != "reply" {
		t.Fatal("last main response and paired tool result missing")
	}
	message := next.Items[len(next.Items)-1]
	if message.Role != "user" || !strings.HasPrefix(message.Text, "# Turn\n") {
		t.Fatal(message)
	}
	requireText(t, message.Text, "## Base\nmain 그대로", "## Draft\nrevision 1\n"+string(chat.Draft), "## Goals", "## Message\ncontinue 原文", "## Finish")
	second = readDesignTurn(t, f, second)
	if second.Answer != "answer 2" || second.Error != "" {
		t.Fatal("first noncached input charged to turn budget", second)
	}
	events, err := f.db.Events(f.ctx, second.RunID)
	if err != nil || continuedNote(events) != first.RunID {
		t.Fatal("continued_from missing", err)
	}
}

func TestDesignerContinueImage(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	prior := seedDesignPrior(t, f, "", f.base, []codex.Item{{Kind: "message", Role: "user", Text: "packet"}}, false)
	png := designPNG(t, 0, 1)
	requests := designerRequests(t, f)
	next := queueDesignInput(t, f, prior.ChatID, store.DesignTurnInput{Text: "look at this", Attachments: []store.DesignAttachment{{Name: "a.png", Mime: "image/png", Data: png}}})
	f.tick()
	finishDesigner(t, f)
	req := readDesignRequest(t, requests)
	last := req.Items[len(req.Items)-1]
	if last.Kind != "message" || last.Role != "user" || !strings.HasPrefix(last.Text, "# Turn\n") || !reflect.DeepEqual(last.Images, []codex.Image{{Mime: "image/png", Data: png}}) {
		t.Fatal("image not on turn user message")
	}
	requireText(t, last.Text, "## Message\nlook at this", "a.png (이미지, 요청에 첨부)")
	row := readDesignTurn(t, f, next)
	events, err := f.db.Events(f.ctx, row.RunID)
	if err != nil || continuedNote(events) != prior.RunID || row.Error != "" || row.Answer != "new answer" {
		t.Fatal("image turn did not continue", row, err)
	}
}

func TestDesignerContinueAfterFailed(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	requests := designerRequests(t, f)
	first := queueDesign(t, f, 0, "successful user")
	f.tick()
	finishDesigner(t, f)
	first = readDesignTurn(t, f, first)
	<-requests
	events, err := f.db.Events(f.ctx, first.RunID)
	if err != nil {
		t.Fatal(err)
	}
	prior, found, err := conversationFromEvents(events)
	if err != nil || !found {
		t.Fatal("successful conversation missing", err)
	}
	// Record a live failed turn with attachments and an additional tool result;
	// none of its run-only investigation may enter the next request.
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			return response(toolCall("list_dir", map[string]any{"path": "."})), nil
		}
		return codex.Response{}, &agent.RunError{Failure: "internal_error", Cause: errors.New("failed investigation")}
	})
	failed := queueDesignInput(t, f, first.ChatID, store.DesignTurnInput{Text: "failed question 原文", Attachments: []store.DesignAttachment{{Name: "missed.png", Mime: "image/png", Data: designPNG(t, 0, 1)}}})
	f.tick()
	finishDesigner(t, f)
	failed = readDesignTurn(t, f, failed)
	if failed.Error != "설계자가 답하지 못했습니다 (internal_error)." || len(failed.Attachments) != 1 {
		t.Fatal("did not exercise failed turn", failed)
	}
	// A second missed turn verifies that messages keep their chronological order.
	f.clock.advance(time.Second)
	secondFailed := queueDesign(t, f, first.ChatID, "second failed question")
	f.tick()
	finishDesigner(t, f)
	secondFailed = readDesignTurn(t, f, secondFailed)
	if secondFailed.Error != failed.Error {
		t.Fatal(secondFailed)
	}
	requests = designerRequests(t, f)
	next := queueDesign(t, f, first.ChatID, "this turn")
	f.tick()
	finishDesigner(t, f)
	req := readDesignRequest(t, requests)
	if len(req.Items) != len(prior.Items)+1 || !reflect.DeepEqual(req.Items[:len(prior.Items)], prior.Items) {
		t.Fatal("request did not start with successful run conversation")
	}
	last := req.Items[len(req.Items)-1]
	missed := "## 답하지 못한 메시지\n- " + failed.CreatedAt.Format(time.RFC3339) + ": failed question 原文 (첨부 1개는 다시 보내지 않았다)\n- " + secondFailed.CreatedAt.Format(time.RFC3339) + ": second failed question\n"
	requireText(t, last.Text, missed, "## Message\nthis turn")
	if strings.Index(last.Text, missed) >= strings.Index(last.Text, "## Message") || len(last.Images) != 0 {
		t.Fatal("missed messages misplaced or attachments resent")
	}
	row := readDesignTurn(t, f, next)
	events, err = f.db.Events(f.ctx, row.RunID)
	if err != nil || continuedNote(events) != first.RunID || row.Error != "" || row.Answer != "new answer" {
		t.Fatal("did not continue from successful run", row, err)
	}
}

func TestDesignerContinueImageLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                                               string
		priorCount, currentCount, priorBytes, currentBytes int
		continued                                          bool
	}{
		{"count-over", 18, 3, 0, 0, false},
		{"count-under", 2, 1, 0, 0, true},
		{"count-at", 18, 2, 0, 0, true},
		{"bytes-over", 4, 1, 14 << 20, 2 << 20, false},
		{"bytes-at", 4, 1, 14 << 20, 1 << 20, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			old := designTurnImages(t, tc.priorCount, tc.priorBytes)
			items := []codex.Item{{Kind: "message", Role: "user", Text: "packet", Images: old[:1]}, {Kind: "message", Role: "user", Text: "previous turn", Images: old[1:]}}
			prior := seedDesignPrior(t, f, "", f.base, items, false)
			var attachments []store.DesignAttachment
			for i, image := range designTurnImages(t, tc.currentCount, tc.currentBytes) {
				attachments = append(attachments, store.DesignAttachment{Name: fmt.Sprintf("%d.png", i), Mime: image.Mime, Data: image.Data})
			}
			requests := designerRequests(t, f)
			next := queueDesignInput(t, f, prior.ChatID, store.DesignTurnInput{Text: "next", Attachments: attachments})
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			last := req.Items[len(req.Items)-1]
			if strings.HasPrefix(last.Text, "# Turn\n") != tc.continued {
				t.Fatal("wrong image-limit decision")
			}
			assertDesignImageLimits(t, req.Items)
			if tc.continued {
				if !reflect.DeepEqual(req.Items[:len(items)], items) || len(last.Images) != tc.currentCount {
					t.Fatal("continued request lost images")
				}
			} else if len(req.Items) != 1 || !strings.HasPrefix(last.Text, "# Chat\n") || !strings.Contains(f.log.String(), `"level":"WARN","msg":"design turn starts fresh"`) || !strings.Contains(f.log.String(), `"reason":"images over request limit"`) {
				t.Fatal("missing fresh packet/image WARN", f.log.String())
			}
			row := readDesignTurn(t, f, next)
			events, err := f.db.Events(f.ctx, row.RunID)
			if err != nil || (continuedNote(events) == prior.RunID) != tc.continued || row.Error != "" || row.Answer != "new answer" {
				t.Fatal("incorrect final turn/note", row, err)
			}
		})
	}
}

func assertDesignImageLimits(t *testing.T, items []codex.Item) {
	count, size := 0, 0
	for _, item := range items {
		count += len(item.Images)
		for _, image := range item.Images {
			size += len(image.Data)
		}
	}
	if count > 20 || size > designImageBytes {
		t.Fatal("sent request exceeding image limits", count, size)
	}
}

func designTurnImages(t *testing.T, count, size int) []codex.Image {
	var images []codex.Image
	for i := 0; i < count; i++ {
		data := designPNG(t, size/count, byte(i))
		images = append(images, codex.Image{Mime: "image/png", Data: data})
	}
	return images
}

func TestDesignerContinueFresh(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"no-prior", "no-run", "failed", "events", "no-events", "provider", "image", "changes-error", "base-absent", "draft-large", "attachment-large", "changes-large", "limit", "stopped", "delta-A", "delta-B"} {
		continued := mode == "limit" || mode == "stopped" || mode == "delta-A" || mode == "provider" || mode == "image" || mode == "delta-B"
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			f.e.deps.Roles.Designer.ContextTokens = 200000
			requests := designerRequests(t, f)
			prior, input := prepareDesignFresh(t, f, mode)
			next := queueDesignInput(t, f, prior.ChatID, input)
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			message := req.Items[len(req.Items)-1].Text
			if strings.HasPrefix(message, "# Turn\n") != continued {
				t.Fatalf("continued=%t items=%d last=%.100s", continued, len(req.Items), message)
			}
			if !continued && (len(req.Items) != 1 || !strings.HasPrefix(message, "# Chat\n") || !strings.Contains(f.log.String(), `"level":"WARN","msg":"design turn starts fresh"`)) {
				t.Fatal("missing fresh packet/WARN", f.log.String())
			}
			row := readDesignTurn(t, f, next)
			if row.Error != "" || row.Answer != "new answer" {
				t.Fatal("fresh/continued decision did not precede request", row)
			}
			events, err := f.db.Events(f.ctx, row.RunID)
			if err != nil || (continuedNote(events) == prior.RunID && prior.RunID > 0) != continued {
				t.Fatal("wrong continuation note", err)
			}
		})
	}
}

func prepareDesignFresh(t *testing.T, f *fixture, mode string) (store.DesignTurn, store.DesignTurnInput) {
	input := store.DesignTurnInput{Text: "next user"}
	if mode == "no-prior" {
		return store.DesignTurn{}, input
	}
	if mode == "no-run" {
		prior := queueDesign(t, f, 0, "no run")
		answerDesignInput(t, f, prior)
		return prior, input
	}
	line := ""
	switch mode {
	case "failed":
		line = "설계자가 답하지 못했습니다 (internal_error)."
	case "limit":
		line = designBudgetLine
	case "stopped":
		line = "사용자가 정지했습니다."
	}
	items := []codex.Item{{Kind: "message", Role: "user", Text: "original packet"}}
	if mode == "attachment-large" {
		items[0].Text += strings.Repeat("p", 50000)
		input.Attachments = []store.DesignAttachment{{Name: "large.txt", Mime: "text/plain", Data: []byte(strings.Repeat("a", 60000))}}
	}
	if mode == "no-events" {
		items = nil
	}
	base := f.base
	if mode == "base-absent" {
		base = ""
	}
	prior := seedDesignPrior(t, f, line, base, items, strings.HasPrefix(mode, "delta-"))
	adjustDesignFresh(t, f, prior, &input, mode)
	return prior, input
}

func adjustDesignFresh(t *testing.T, f *fixture, prior store.DesignTurn, input *store.DesignTurnInput, mode string) {
	switch mode {
	case "events":
		if err := f.db.AppendEvent(f.ctx, prior.RunID, agent.ModelRequest, `{"items":"invalid"}`, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	case "provider", "delta-B":
		input.Model = `{"provider":"claude","model":"designer","context_tokens":200000}`
	case "image":
		input.Attachments = []store.DesignAttachment{{Name: "a.png", Mime: "image/png", Data: designPNG(t, 0, 1)}}
	case "draft-large":
		if _, err := f.db.SaveDesignDraft(f.ctx, prior.ChatID, []byte(briefJSON(map[string]string{"design": strings.Repeat("d", 98000)})), f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	case "changes-error":
		f.moveMain(f.emptyCommit())
		f.failNext("ChangedFiles", errors.New("changed files failed"))
	case "changes-large":
		setDesignChanges(t, f, true)
	}
}

// Keep the recording Git boundary and one-shot errors, but supply names without
// creating thousands of files that AddWorktree would then have to copy.
type designChangeGit struct {
	Git
	names []string
}

func (g designChangeGit) ChangedFiles(ctx context.Context, base, head string) ([]string, error) {
	_, err := g.Git.ChangedFiles(ctx, base, head)
	return g.names, err
}

func setDesignChanges(t *testing.T, f *fixture, large bool) ([]string, string) {
	names := []string{"changed.go", "other.go"}
	if large {
		names = nil
		for i := 0; i < 2500; i++ {
			names = append(names, fmt.Sprintf("files/%04d-%s.go", i, strings.Repeat("x", 40)))
		}
	}
	// The supplied list alone must cross the protected-input size boundary;
	// rejection must not depend on incidental draft or conversation overhead.
	list := []codex.Item{{Kind: "message", Role: "user", Text: strings.Join(names, "\n")}}
	if agent.ContinuationFits(list, f.e.deps.Roles.Designer.ContextTokens) == large {
		t.Fatal("change list is on the wrong side of the input budget", len(names), len(list[0].Text))
	}
	base := f.emptyCommit()
	f.moveMain(base)
	f.e.deps.Git = designChangeGit{Git: f.git, names: names}
	return names, base
}

func TestDesignerContinueChangeLimit(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"small", "large", "error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			f.e.deps.Roles.Designer.ContextTokens = 200000
			items := []codex.Item{{Kind: "message", Role: "user", Text: "original packet"}}
			prior := seedDesignPrior(t, f, "", f.base, items, false)
			names, base := setDesignChanges(t, f, mode == "large")
			reason := "continuation input does not fit"
			if mode == "error" {
				f.failNext("ChangedFiles", errors.New("changed files failed"))
				reason = "read changed design files: changed files failed"
			}
			requests := designerRequests(t, f)
			next := queueDesign(t, f, prior.ChatID, "next user")
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			if calls := f.calls("ChangedFiles"); !reflect.DeepEqual(calls, []string{fmt.Sprintf("ChangedFiles [%s %s]", f.base, base)}) {
				t.Fatal("did not consume the changed-base list", calls)
			}
			message := req.Items[len(req.Items)-1].Text
			wantNote := int64(0)
			if mode == "small" {
				prefix := append(append([]codex.Item(nil), items...), codex.Item{Kind: "message", Role: "assistant", Text: "previous answer"})
				want := fmt.Sprintf("main %.12s..%.12s\n%s\n직전 턴에 읽은 이 파일들의 내용은 지금과 다를 수 있다.\n", f.base, base, strings.Join(names, "\n"))
				assertDesignChangedPacket(t, req, prefix, want)
				if strings.Contains(f.log.String(), `"msg":"design turn starts fresh"`) {
					t.Fatal("unexpected fresh WARN", f.log.String())
				}
				wantNote = prior.RunID
			} else if len(req.Items) != 1 || !strings.HasPrefix(message, "# Chat\n") || !strings.Contains(f.log.String(), `"level":"WARN","msg":"design turn starts fresh"`) || !strings.Contains(f.log.String(), `"reason":"`+reason+`"`) {
				t.Fatal("missing fresh packet or rejection reason", req.Items, f.log.String())
			}
			row := readDesignTurn(t, f, next)
			events, err := f.db.Events(f.ctx, row.RunID)
			if err != nil || continuedNote(events) != wantNote || row.Error != "" || row.Answer != "new answer" {
				t.Fatal("incorrect final turn/note", row, err)
			}
		})
	}
}

func assertDesignChangedPacket(t *testing.T, req codex.Request, prefix []codex.Item, wantBase string) {
	if len(req.Items) != len(prefix)+1 || !reflect.DeepEqual(req.Items[:len(prefix)], prefix) {
		t.Fatal("small change list did not continue the prior conversation", req.Items)
	}
	message := req.Items[len(req.Items)-1].Text
	if !strings.HasPrefix(message, "# Turn\n") {
		t.Fatal("missing turn message", message)
	}
	_, section, _ := strings.Cut(message, "\n## Base\n")
	section, _, _ = strings.Cut(section, "\n## Draft\n")
	if section != wantBase {
		t.Fatal("changed files lost", section)
	}
}

func TestDesignerContinueBase(t *testing.T) {
	t.Parallel()
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprint(changed), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			prior := seedDesignPrior(t, f, "", f.base, []codex.Item{{Kind: "message", Role: "user", Text: "packet"}}, false)
			base := f.base
			var names []string
			if changed {
				files := make(map[string]string)
				for i := 0; i < 250; i++ {
					name := fmt.Sprintf("changed-%03d.go", i)
					names = append(names, name)
					files[name] = "new"
				}
				base = f.commit(files)
				f.moveMain(base)
			}
			requests := designerRequests(t, f)
			queueDesign(t, f, prior.ChatID, "next")
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			text := req.Items[len(req.Items)-1].Text
			if !changed {
				requireText(t, text, "main 그대로 ("+base[:12]+")")
			} else {
				requireText(t, text, "main "+f.base[:12]+".."+base[:12], "직전 턴에 읽은 이 파일들의 내용은 지금과 다를 수 있다.")
				for _, name := range names {
					requireText(t, text, "\n"+name+"\n")
				}
			}
		})
	}
}

func TestDesignerContinueDraft(t *testing.T) {
	t.Parallel()
	for _, saved := range []bool{false, true} {
		t.Run(fmt.Sprint(saved), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			prior := seedDesignPrior(t, f, "사용자가 정지했습니다.", f.base, []codex.Item{{Kind: "message", Role: "user", Text: "packet"}}, false)
			card := ""
			if saved {
				// The store commit succeeds but no tool_result is ever recorded.
				designEvent(t, f, prior.RunID, agent.ModelResponse, codex.Response{Provider: "codex", Model: "designer", Items: []codex.Item{toolCall("save_draft", map[string]any{"design": "draft 原文", "goal": draftGoal("draft")})}})
				// Seed the draft saved before this completed turn was stopped.
				goal := draftGoal("draft")
				goal["design"] = "draft 原文"
				if _, err := f.db.SaveDesignDraft(f.ctx, prior.ChatID, []byte(briefJSON(goal)), f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				chat, _, err := f.db.DesignChat(f.ctx, prior.ChatID)
				if err != nil {
					t.Fatal(err)
				}
				card = string(chat.Draft)
			}
			requests := designerRequests(t, f)
			queueDesign(t, f, prior.ChatID, "next")
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			text := req.Items[len(req.Items)-1].Text
			if !strings.HasPrefix(text, "# Turn\n") {
				t.Fatal("did not continue")
			}
			if saved {
				requireText(t, text, "## Draft\nrevision 1\n"+card)
			} else {
				requireText(t, text, "## Draft\n아직 없음")
			}
			for _, item := range req.Items {
				if item.Name == "save_draft" {
					t.Fatal("unanswered save_draft kept")
				}
			}
		})
	}
}

// A successful compaction never writes design_turns or design_attachments.
// The run below exercises the engine continuation and actual checkpoint path.
func TestDesignerCompactionKeepsChat(t *testing.T) {
	t.Parallel()
	f := newGitFixture(t, nil, nil)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and reply. ", 200))
	f.deps.Roles.Designer = Role{Provider: "codex", Model: "designer", ContextTokens: 200000}
	f.e = New(f.deps)
	first := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "original user", Attachments: []store.DesignAttachment{{Name: "first.txt", Mime: "text/plain", Data: []byte("attachment 原文")}}})
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: 1, BaseCommit: f.base, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	seedDesignChatCompaction(t, f, first, id)
	_, before, err := f.db.DesignChat(f.ctx, first.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	attachments, err := f.db.DesignAttachments(f.ctx, first.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.advance(time.Second)
	next := queueDesign(t, f, first.ChatID, "continue after compaction")
	requests := make(chan codex.Request, 3)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		r := response(toolCall("reply", map[string]any{"text": "new answer"}))
		if req.Instructions == agent.CheckpointInstructions {
			r = response(codex.Item{Kind: "message", Role: "assistant", Text: `{"notes":["previous investigation"]}`})
		}
		r.Provider, r.Model = req.Provider, req.Model
		return r, nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, next)
	events, err := f.db.Events(f.ctx, row.RunID)
	if err != nil || continuedNote(events) != id || row.Answer != "new answer" {
		t.Fatal(row, err)
	}
	compacted := false
	for _, event := range events {
		compacted = compacted || event.Kind == agent.Note && strings.Contains(event.Payload, `"compaction"`)
	}
	if !compacted {
		t.Fatal("compaction did not execute")
	}
	_, after, err := f.db.DesignChat(f.ctx, first.ChatID)
	if err != nil || !reflect.DeepEqual(before, after[:len(before)]) {
		t.Fatal("prior chat rows changed", err)
	}
	afterFiles, err := f.db.DesignAttachments(f.ctx, first.ChatID)
	if err != nil || !reflect.DeepEqual(attachments, afterFiles) {
		t.Fatal("attachment bytes changed", err)
	}
	<-requests // checkpoint request
	main := <-requests
	text := main.Items[len(main.Items)-1].Text
	requireText(t, text, "# Turn\n", "continue after compaction")
}

func seedDesignChatCompaction(t *testing.T, f *fixture, first store.DesignTurn, id int64) {
	items := []codex.Item{{Kind: "message", Role: "user", Text: "packet"}, {Kind: "message", Role: "user", Text: "# Turn\nprevious turn"}, {Kind: "function_call", CallID: "old", Name: "read_file", Arguments: `{"path":"large.go"}`}, {Kind: "function_call_output", CallID: "old", Output: strings.Repeat("x", 250000)}}
	designEvent(t, f, id, agent.ModelRequest, codex.Request{Items: items})
	designEvent(t, f, id, agent.ModelResponse, codex.Response{Provider: "codex", Model: "designer", Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "latest answer"}}})
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", "null", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AnswerDesignTurn(f.ctx, first.ID, id, "original answer", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	// Include a stopped turn, so error and timestamps are checked too.
	stopped := queueDesign(t, f, first.ChatID, "stopped user")
	if err := f.db.FailDesignTurn(f.ctx, stopped.ID, id, "사용자가 정지했습니다.", store.DesignTurnMeta{}); err != nil {
		t.Fatal(err)
	}
}
