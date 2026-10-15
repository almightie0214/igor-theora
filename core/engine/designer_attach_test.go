package engine

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const designChosenModel = `{"provider":"claude","model":"chosen","effort":"high","context_tokens":200000}`

func queueDesignInput(t *testing.T, f *fixture, chat int64, input store.DesignTurnInput) store.DesignTurn {
	chat, id, err := f.db.AddDesignTurn(f.ctx, chat, input, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	return readDesignTurn(t, f, store.DesignTurn{ID: id, ChatID: chat})
}

func readDesignRequest(t *testing.T, requests <-chan codex.Request) codex.Request {
	select {
	case req := <-requests:
		return req
	default:
		t.Fatal("designer finished without sending a request")
		return codex.Request{}
	}
}

func answerDesignInput(t *testing.T, f *fixture, turn store.DesignTurn) {
	if err := f.db.AnswerDesignTurn(f.ctx, turn.ID, seedDesignPosition(t, f, turn), "지난 답", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func designPNG(t *testing.T, size int, tag byte) []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	data := append(out.Bytes(), bytes.Repeat([]byte{tag}, max(1, size-out.Len()))...)
	return data
}

func TestDesignChosenModelAndMeta(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"default", "chosen", "failed"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			role := &f.e.deps.Roles.Designer
			role.Effort, role.ServiceTier = "low", "priority"
			role.Fallback = []codex.Target{{Provider: "xai", Model: "alternate"}}
			input := store.DesignTurnInput{Text: "모델 확인"}
			provider, model, effort, tier, window := "codex", "designer", "low", "priority", 166667
			if mode != "default" {
				input.Model = designChosenModel
				provider, model, effort, tier, window = "claude", "chosen", "high", "", 200000
			}
			turn := queueDesignInput(t, f, 0, input)
			a := &attemptState{task: graph.Task{GoalID: store.DesignGoal, ID: store.DesignTask}, stage: "design"}
			spec, err := f.e.designSpec(f.ctx, a, turn, "packet")
			if err != nil || spec.ContextTokens != window || spec.Limits.MaxInputChars != window*12/5 {
				t.Fatal(spec.Limits, spec.ContextTokens, err)
			}
			// These scripted response targets need their own explicit windows;
			// they no longer borrow the initial spec target's window.
			f.write(".theora/config/theora.json", fmt.Sprintf(`{"roles":{"reviewer":[{"provider":"xai","model":"answered-0","effort":"high","context_tokens":%d},{"provider":"xai","model":"answered-1","effort":"high","context_tokens":%d}]}}`, window, window))
			if mode != "default" && spec.Fallback != nil || mode == "default" && !reflect.DeepEqual(spec.Fallback, role.Fallback) {
				t.Fatal("unexpected fallback", spec.Fallback)
			}
			if mode == "failed" {
				f.e.deps.Limits.MaxTotalTokens = 1
			}
			requests := make(chan codex.Request, 2)
			f.provider.set("/"+model, func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				requests <- req
				r := response(toolCall("list_dir", map[string]any{"path": "."}))
				if n > 0 {
					r = response(toolCall("reply", map[string]any{"text": "답"}))
				}
				r.Provider, r.Model, r.Usage.Input = "xai", fmt.Sprintf("answered-%d", n), 31+n
				return r, nil
			})
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			checkDesignRequest(t, req, codex.Target{Provider: provider, Model: model, Effort: effort, ServiceTier: tier}, spec.Fallback)
			if strings.Contains(req.Items[0].Text, "# Attachments") || len(req.Items[0].Images) != 0 {
				t.Fatal("empty attachment section or images")
			}
			last := 1
			if mode == "failed" {
				last = 0
			}
			checkDesignMeta(t, readDesignTurn(t, f, turn), last, window, mode == "failed")
		})
	}
}

func checkDesignRequest(t *testing.T, req codex.Request, target codex.Target, fallback []codex.Target) {
	if req.Provider != target.Provider || req.Model != target.Model || req.Effort != target.Effort || req.ServiceTier != target.ServiceTier || !reflect.DeepEqual(req.Fallback, fallback) {
		t.Fatal("unexpected request target", req.Provider, req.Model, req.Effort, req.ServiceTier, req.Fallback)
	}
}

func checkDesignMeta(t *testing.T, row store.DesignTurn, last, window int, failed bool) {
	if row.AnsweredModel != fmt.Sprintf("xai/answered-%d", last) || row.ContextUsed != int64(31+last) || row.ContextWindow != int64(window) {
		t.Fatal(row)
	}
	if failed && row.Error != designBudgetLine || !failed && row.Answer != "답" {
		t.Fatal(row)
	}
}

func TestDesignInvalidModel(t *testing.T) {
	t.Parallel()
	for _, model := range []string{"{", `{}`, `{"provider":"claude","model":"chosen","context_tokens":0}`} {
		t.Run(model, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "잘못된 선택", Model: model})
			f.tick()
			finishDesigner(t, f)
			if f.provider.requestCount() != 0 || readDesignTurn(t, f, turn).Error == "" {
				t.Fatal("invalid selection was sent or not failed")
			}
		})
	}
}

func TestDesignAttachmentRequest(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	old := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "지난 메시지", Attachments: []store.DesignAttachment{
		{Name: "a.md", Mime: "text/plain", Data: []byte("지난 본문")},
		{Name: "b.png", Mime: "image/png", Data: designPNG(t, 0, 1)},
	}})
	answerDesignInput(t, f, old)
	turn := queueDesignInput(t, f, old.ChatID, store.DesignTurnInput{Text: "이번 메시지", Model: designChosenModel, Attachments: []store.DesignAttachment{
		{Name: "now.md", Mime: "text/plain", Data: []byte("이번 본문\n```\n코드")},
		{Name: "now.png", Mime: "image/png", Data: designPNG(t, 0, 2)},
	}})
	other := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "다른 대화", Attachments: []store.DesignAttachment{{Name: "other.md", Mime: "text/plain", Data: []byte("다른 본문")}}})
	answerDesignInput(t, f, other)
	requests := make(chan codex.Request, 1)
	f.provider.set("/chosen", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "답"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	req := readDesignRequest(t, requests)
	packet := req.Items[0].Text
	requireText(t, packet, "# Message\n이번 메시지\n\n# Attachments", "(첨부: a.md, b.png)",
		fmt.Sprintf("## %d a.md\n```\n지난 본문\n```", old.ID), fmt.Sprintf("## %d b.png (이미지, 요청에 첨부)", old.ID),
		fmt.Sprintf("## %d now.md\n~~~\n이번 본문\n```\n코드\n~~~", turn.ID), fmt.Sprintf("## %d now.png (이미지, 요청에 첨부)", turn.ID))
	conversation := strings.Split(strings.Split(packet, "# Conversation\n")[1], "\n# Draft")[0]
	if strings.Contains(conversation, "지난 본문") || strings.Contains(packet, "다른 본문") {
		t.Fatal("attachment body in conversation or another chat leaked")
	}
	files, err := f.db.DesignAttachments(f.ctx, turn.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	want := []codex.Image{{Mime: files[1].Mime, Data: files[1].Data}, {Mime: files[3].Mime, Data: files[3].Data}}
	if req.Items[0].Role != "user" || !reflect.DeepEqual(req.Items[0].Images, want) {
		t.Fatal("images not on request user item")
	}
	if strings.Index(packet, fmt.Sprintf("## %d a.md", old.ID)) > strings.Index(packet, fmt.Sprintf("## %d now.md", turn.ID)) {
		t.Fatal("attachments not in turn order")
	}
}

func TestDesignImageHistoryLimits(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"bytes", "count"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turns, perTurn, size := 4, 1, 5*1024*1024
			wantCount, omitted := 3, 1
			if mode == "count" {
				turns, perTurn, size, wantCount, omitted = 5, 5, 0, 20, 5
			}
			var turn store.DesignTurn
			for i := 0; i < turns; i++ {
				files := []store.DesignAttachment{}
				for j := 0; j < perTurn; j++ {
					files = append(files, store.DesignAttachment{Name: fmt.Sprintf("%d-%d.png", i, j), Mime: "image/png", Data: designPNG(t, size, byte(i*perTurn+j))})
				}
				turn = queueDesignInput(t, f, turn.ChatID, store.DesignTurnInput{Text: "이미지", Attachments: files})
				if i < turns-1 {
					answerDesignInput(t, f, turn)
				}
			}
			requests := make(chan codex.Request, 1)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requests <- req
				return response(toolCall("reply", map[string]any{"text": "답"})), nil
			})
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			files, err := f.db.DesignAttachments(f.ctx, turn.ChatID)
			if err != nil {
				t.Fatal(err)
			}
			want := []codex.Image{}
			for i, file := range files {
				status := "이미지, 요청에 첨부"
				if i < omitted {
					status = "이미지, 이번 요청에 없음"
				} else {
					want = append(want, codex.Image{Mime: file.Mime, Data: file.Data})
				}
				requireText(t, req.Items[0].Text, fmt.Sprintf("## %d %s (%s)", file.TurnID, file.Name, status))
			}
			if len(req.Items[0].Images) != wantCount || !reflect.DeepEqual(req.Items[0].Images, want) {
				t.Fatal("history images selected or ordered incorrectly")
			}
		})
	}
}

func TestDesignTextBudget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ window, rest, want int }{{200000, 10000, 60000}, {200000, 190000, 26000}, {200000, 220000, 0}, {1000000, 0, 262144}} {
		t.Run(fmt.Sprintf("%d-%d", tc.window, tc.rest), func(t *testing.T) {
			t.Parallel()
			if got := designTextBudget(tc.window, tc.rest); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestDesignLongDelimiterAttachmentRequest(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"backticks", "tildes", "both"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			old := queueDesign(t, f, 0, "초안 대화")
			answerDesignInput(t, f, old)
			draft := draftGoal("delimiter-draft")
			draft["design"] = strings.Repeat("d", 100000)
			if _, err := f.db.SaveDesignDraft(f.ctx, old.ChatID, []byte(briefJSON(draft)), f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			body, mark := strings.Repeat("`", 60000), "~~~"
			if mode == "tildes" {
				body, mark = strings.Repeat("~", 60000), "```"
			}
			files := []store.DesignAttachment{{Name: "long.md", Mime: "text/plain", Data: []byte(body)}}
			if mode == "both" {
				body = strings.Repeat("`", 30000) + "\n" + strings.Repeat("~", 29999)
				files[0].Data = []byte(body)
				files = append(files, store.DesignAttachment{Name: "small.md", Mime: "text/plain", Data: []byte(strings.Repeat("s", 1000))})
			}
			turn := queueDesignInput(t, f, old.ChatID, store.DesignTurnInput{Text: "긴 구분자", Model: designChosenModel, Attachments: files})
			requests := make(chan codex.Request, 1)
			f.provider.set("/chosen", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requests <- req
				r := response(toolCall("reply", map[string]any{"text": "첨부 답"}))
				r.Provider, r.Model = req.Provider, req.Model
				return r, nil
			})
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			packet := req.Items[0].Text
			if req.Items[0].Role != "user" || utf8.RuneCountInString(packet) > 216000 {
				t.Fatal("attachment request exceeds packet budget")
			}
			if mode == "both" {
				requireText(t, packet, "long.md (본문은 이번 요청에 없음)", "small.md\n```\n"+strings.Repeat("s", 1000)+"\n```")
				checkDesignTextOmission(t, files, packet, "long.md")
			} else {
				requireText(t, packet, "long.md\n"+mark+"\n"+body+"\n"+mark)
			}
			if row := readDesignTurn(t, f, turn); row.Answer != "첨부 답" || row.Error != "" || row.ContextWindow != 200000 {
				t.Fatal(row)
			}
		})
	}
}

func checkDesignTextOmission(t *testing.T, files []store.DesignAttachment, packet, name string) {
	for _, file := range files {
		if file.Name == name && strings.Contains(packet, string(file.Data)) {
			t.Fatal("excluded text body was still sent")
		}
	}
}

func TestDesignTextAttachmentLimits(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"oversized", "history", "rest"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			old := queueDesignInput(t, f, 0, store.DesignTurnInput{Text: "最初", Attachments: []store.DesignAttachment{{Name: "old.md", Mime: "text/plain", Data: []byte(strings.Repeat("旧", 20000))}}})
			answerDesignInput(t, f, old)
			input := store.DesignTurnInput{Text: "첨부 확인", Model: designChosenModel}
			included, excluded := "", "old.md"
			switch mode {
			case "oversized":
				input.Attachments = []store.DesignAttachment{{Name: "large.md", Mime: "text/plain", Data: []byte(strings.Repeat("大", 70000))}, {Name: "small.md", Mime: "text/plain", Data: []byte(strings.Repeat("小", 10000))}}
				included, excluded = "small.md", "large.md"
			case "history":
				recent := queueDesignInput(t, f, old.ChatID, store.DesignTurnInput{Text: "最近", Attachments: []store.DesignAttachment{{Name: "recent.md", Mime: "text/plain", Data: []byte(strings.Repeat("新", 20000))}}})
				answerDesignInput(t, f, recent)
				input.Attachments = []store.DesignAttachment{{Name: "current.md", Mime: "text/plain", Data: []byte(strings.Repeat("今", 30000))}}
				included = "recent.md"
			case "rest":
				// Draft makes the remaining packet leave less than 10,000 runes.
				draft := draftGoal("budget-draft")
				draft["design"] = strings.Repeat("草", 210000)
				if _, err := f.db.SaveDesignDraft(f.ctx, old.ChatID, []byte(briefJSON(draft)), f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				input.Attachments = []store.DesignAttachment{{Name: "rest.md", Mime: "text/plain", Data: []byte(strings.Repeat("余", 10000))}}
				excluded = "rest.md"
			}
			turn := queueDesignInput(t, f, old.ChatID, input)
			requests := make(chan codex.Request, 1)
			f.provider.set("/chosen", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requests <- req
				return response(toolCall("reply", map[string]any{"text": "답"})), nil
			})
			f.tick()
			finishDesigner(t, f)
			req := readDesignRequest(t, requests)
			packet := req.Items[0].Text
			requireText(t, packet, excluded+" (본문은 이번 요청에 없음)")
			files, err := f.db.DesignAttachments(f.ctx, turn.ChatID)
			if err != nil {
				t.Fatal(err)
			}
			checkDesignTextOmission(t, files, packet, excluded)
			if included != "" {
				requireText(t, packet, included+"\n```\n")
			}
			if mode == "history" {
				requireText(t, packet, "current.md\n```\n"+strings.Repeat("今", 30000))
			}
			if mode == "oversized" {
				if strings.Contains(packet, strings.Repeat("大", 70000)) || !strings.Contains(packet, strings.Repeat("小", 10000)) {
					t.Fatal("file skipping did not use rune budget")
				}
			}
			if utf8.RuneCountInString(packet) > 216000 {
				t.Fatal("attachment packet exceeded window budget")
			}
			if readDesignTurn(t, f, turn).Answer != "답" {
				t.Fatal("attachment run failed")
			}
		})
	}
}
