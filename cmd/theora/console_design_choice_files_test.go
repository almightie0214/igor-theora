package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleDesignChoiceFiles(t *testing.T) {
	testHome(t)
	_, s, c, h := assistantConsole(t)
	ctx := contractContext(t)
	c.wakeEngine = func(string, string) {}
	question := func() store.DesignDelivery {
		q, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "ask", AcceptsChoices: true}, c.now())
		designOK(t, err)
		card := json.RawMessage(`{"questions":[{"title":"方向","options":[{"id":"a","label":"수정"}]},{"title":"참고","options":[{"id":"b","label":"없음"}]}]}`)
		designOK(t, s.AnswerDesignTurn(ctx, q.ID, 0, "choose", store.DesignTurnMeta{Decision: card}, c.now()))
		return q
	}
	imageBytes := designChoiceLargePNG(t)
	file := map[string]any{"name": "shot.png", "mime": "image/png", "data": imageBytes}
	q := question()
	payload := map[string]any{"chat": q.ChatID, "source_turn_id": q.ID, "request_id": "files", "answers": []any{
		map[string]any{"option_id": "a", "text": "이 부분 수정"},
		map[string]any{"text": "화면 참고", "attachments": []any{file}},
	}}
	body := string(mustJSON(t, payload))
	if len(body) <= 64*1024 {
		t.Fatal("fixture must cross the default write limit", len(body))
	}
	out := consolePost(h, "/design/choice/answer", body)
	designStatus(t, out, 200, "")
	var accepted struct{ Turn int64 }
	designOK(t, json.Unmarshal(out.Body.Bytes(), &accepted))
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", q.ChatID))
	turns := detail["turns"].([]any)
	answer := turns[len(turns)-1].(map[string]any)
	files := answer["attachments"].([]any)
	if answer["id"] != float64(accepted.Turn) || answer["text"] != "方向: 수정 — 이 부분 수정\n참고: 화면 참고 (첨부: shot.png)" || len(files) != 1 {
		t.Fatal(answer)
	}
	meta := files[0].(map[string]any)
	if meta["name"] != "shot.png" || meta["mime"] != "image/png" || meta["size"] != float64(len(imageBytes)) {
		t.Fatal(meta)
	}
	data := consoleGetRequest(h, fmt.Sprintf("/api/design/attachment/%.0f", meta["id"]))
	if data.Code != 200 || !bytes.Equal(data.Body.Bytes(), imageBytes) {
		t.Fatal("answer attachment bytes differ", data.Code)
	}
	t.Run("rejections", func(t *testing.T) {
		q := question()
		base := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"request_id":"invalid",`, q.ChatID, q.ID)
		badFile := map[string]any{"name": "shot.png", "mime": "image/png", "data": []byte("not png")}
		for _, tc := range []struct{ name, body string }{
			{"body limit", base + `"answers":[{"option_id":"a"},{"text":"x"}]}` + strings.Repeat(" ", 16*1024*1024)},
			{"top files", base + `"answers":[{"option_id":"a"},{"text":"x"}],"attachments":` + string(mustJSON(t, []any{file})) + `}`},
			{"MIME", base + `"answers":[{"option_id":"a"},{"attachments":` + string(mustJSON(t, []any{badFile})) + `}]}`},
			{"blank note", base + `"answers":[{"option_id":"a","text":"  "},{"text":"x"}]}`},
			{"empty note", base + `"answers":[{"option_id":"a","text":""},{"text":"x"}]}`},
			{"note limit", base + `"answers":[{"option_id":"a","text":"` + strings.Repeat("x", 32768) + `"},{"text":"x"}]}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				designStatus(t, consolePost(h, "/design/choice/answer", tc.body), 400, "")
				chat, turns, err := s.DesignChat(ctx, q.ChatID)
				designOK(t, err)
				files, err := s.DesignAttachments(ctx, q.ChatID)
				designOK(t, err)
				if chat.PendingChoiceID != q.ID || len(turns) != 1 || len(files) != 0 {
					t.Fatal("rejected answer changed question", chat, turns, files)
				}
			})
		}
		body := base + `"answers":[{"option_id":"a"},{"attachments":` + string(mustJSON(t, []any{file})) + `}]}`
		designStatus(t, consolePost(h, "/design/choice/answer", body), 200, "")
	})
}

func designChoiceLargePNG(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(rng.Intn(256)), byte(rng.Intn(256)), byte(rng.Intn(256)), 255
	}
	var out bytes.Buffer
	designOK(t, png.Encode(&out, img))
	if out.Len() < 100*1024 {
		t.Fatal("fixture PNG must be at least 100 KiB", out.Len())
	}
	return out.Bytes()
}
