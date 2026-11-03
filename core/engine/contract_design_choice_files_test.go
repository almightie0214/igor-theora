package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func caseDesignerChoiceFiles(t *testing.T) { synctest.Test(t, bubblecaseDesignerChoiceFiles) }

func bubblecaseDesignerChoiceFiles(t *testing.T) {

	f := newDesignFixture(t, nil)
	chat, source, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{
		Text: "화면을 어떻게 바꿀까요?", AcceptsChoices: true,
		Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`,
	}, f.clock.Now())
	designOK(t, err)
	card := json.RawMessage(`{"questions":[{"title":"화면 변경","options":[{"id":"a","label":"그대로"},{"id":"b","label":"수정"}],"recommended":"b"}]}`)
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("reply", map[string]any{"text": "변경할 화면을 알려 주세요", "decision": card})), nil
		}
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "첨부를 확인했습니다"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	var shot bytes.Buffer
	designOK(t, png.Encode(&shot, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	body := "카드 답의 텍스트 첨부 본문\n둘째 줄"
	answer, err := f.db.AnswerDesignChoice(f.ctx, chat, source,
		[]store.DesignAnswer{{Text: "화면 참고", Files: 2}},
		store.DesignTurnInput{RequestID: "choice-files", Attachments: []store.DesignAttachment{
			{Name: "shot.png", Mime: "image/png", Data: shot.Bytes()},
			{Name: "note.txt", Mime: "text/plain", Data: []byte(body)},
		}}, f.clock.Now())
	designOK(t, err)
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	requireText(t, requestText(req), "## Message\n화면 변경: 화면 참고 (첨부: shot.png, note.txt)", "# Attachments\n", "note.txt", body)
	var images []codex.Image
	for _, item := range req.Items {
		images = append(images, item.Images...)
	}
	if len(images) != 1 || images[0].Mime != "image/png" || !bytes.Equal(images[0].Data, shot.Bytes()) {
		t.Fatalf("answer image not delivered unchanged: %+v", images)
	}
	row := readDesignTurn(t, f, answer.DesignTurn)
	if row.Kind != "answer" || row.Answer != "첨부를 확인했습니다" || row.Error != "" {
		t.Fatalf("answer turn did not finish: %+v", row)
	}
}
