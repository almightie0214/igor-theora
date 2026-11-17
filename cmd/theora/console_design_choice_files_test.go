package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleDesignChoiceAnswers(t *testing.T) {
	testHome(t)
	_, s, c, h := assistantConsole(t)
	designStatus(t, consolePost(h, "/settings/language", `{"language":"en"}`), 200, "")
	ctx := contractContext(t)
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	question := func() store.DesignDelivery {
		q, err := s.AcceptDesignTurn(ctx, 0, store.DesignTurnInput{Text: "ask", AcceptsChoices: true}, c.now())
		designOK(t, err)
		card := json.RawMessage(`{"questions":[{"title":"方向","options":[{"id":"a","label":"수정"}]},{"title":"참고","options":[{"id":"b","label":"없음"}]}]}`)
		designOK(t, s.AnswerDesignTurn(ctx, q.ID, 0, "choose", store.DesignTurnMeta{Decision: card}, c.now()))
		return q
	}
	q := question()
	base := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"request_id":"answer",`, q.ChatID, q.ID)
	valid := base + `"answers":[{"option_id":"a","text":"덧붙인 글\n다음 줄"},{"option_id":"b"}]}`
	for _, tc := range []struct{ name, body, error string }{
		{"whitespace text", base + `"answers":[{"option_id":"a","text":" \n\t　"},{"option_id":"b"}]}`, "답 text는 공백만일 수 없습니다"},
		{"text without option", base + `"answers":[{"text":"note"},{"option_id":"b"}]}`, "option_id가 질문에 없습니다"},
		{"text total limit", base + `"answers":[{"option_id":"a","text":"` + strings.Repeat("x", 16*1024) + `"},{"option_id":"b","text":"` + strings.Repeat("x", 16*1024+1) + `"}]}`, "답 text는 합계 32 KiB 이하여야 합니다"},
		{"attachments", base + `"answers":[{"option_id":"a","attachments":[{"name":"n.txt","mime":"text/plain","data":"eA=="}]},{"option_id":"b"}]}`, `unknown field "attachments"`},
		{"top attachments", base + `"answers":[{"option_id":"a"},{"option_id":"b"}],"attachments":[]}`, `unknown field "attachments"`},
		{"empty option", base + `"answers":[{},{"option_id":"b"}]}`, "option_id가 질문에 없습니다"},
		{"wrong question", base + `"answers":[{"option_id":"b"},{"option_id":"a"}]}`, "option_id가 질문에 없습니다"},
		{"answer count", base + `"answers":[{"option_id":"a"}]}`, "답의 수가 질문 수와 다릅니다"},
		{"body limit", valid + strings.Repeat(" ", 64*1024), "JSON body exceeds 64 KiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := consolePost(h, "/design/choice/answer", tc.body)
			// The response is JSON, so compare the decoded error rather than escaped wire text.
			designStatus(t, out, 400, "")
			var response struct{ Error string }
			designOK(t, json.Unmarshal(out.Body.Bytes(), &response))
			if !strings.Contains(response.Error, lang.Text("en", tc.error)) {
				t.Fatal(response.Error, lang.Text("en", tc.error))
			}
			chat, turns, err := s.DesignChat(ctx, q.ChatID)
			designOK(t, err)
			files, err := s.DesignAttachments(ctx, q.ChatID)
			designOK(t, err)
			if chat.PendingChoiceID != q.ID || len(turns) != 1 || len(files) != 0 || wakes != 0 {
				t.Fatal("rejected answer changed question or woke engine", chat, turns, files, wakes)
			}
		})
	}
	out := consolePost(h, "/design/choice/answer", valid)
	designStatus(t, out, 200, "")
	var accepted struct{ Turn int64 }
	designOK(t, json.Unmarshal(out.Body.Bytes(), &accepted))
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", q.ChatID))
	turns := detail["turns"].([]any)
	answer := turns[len(turns)-1].(map[string]any)
	if len(turns) != 2 || answer["id"] != float64(accepted.Turn) || answer["text"] != "方向: 수정 — 덧붙인 글\n  다음 줄\n참고: 없음" || len(answer["attachments"].([]any)) != 0 || detail["chat"].(map[string]any)["pending_choice"] != float64(0) {
		t.Fatal("option answer missing from detail", detail)
	}
	t.Run("text limit includes only notes", func(t *testing.T) { checkConsoleChoiceTextLimit(t, h, question) })
	t.Run("message closes card", func(t *testing.T) {
		q := question()
		before := designRead(t, h, fmt.Sprintf("/api/design/%d", q.ChatID))
		if before["chat"].(map[string]any)["pending_choice"] != float64(q.ID) {
			t.Fatal("fixture must have a pending card", before)
		}
		beforeWakes := wakes
		body := fmt.Sprintf(`{"chat":%d,"request_id":"message","text":"아직 고를 단계가 아닙니다"}`, q.ChatID)
		designStatus(t, consolePost(h, "/design/send", body), 200, "")
		detail := designRead(t, h, fmt.Sprintf("/api/design/%d", q.ChatID))
		turns := detail["turns"].([]any)
		card := turns[0].(map[string]any)
		message := turns[len(turns)-1].(map[string]any)
		if detail["chat"].(map[string]any)["pending_choice"] != float64(0) || card["choice_closed_at"] == nil || len(turns) != 2 || message["text"] != "아직 고를 단계가 아닙니다" || message["kind"] != "" || wakes != beforeWakes+1 {
			t.Fatal("accepted message did not close card and wake engine", detail, wakes)
		}
	})
}

func checkConsoleChoiceTextLimit(t *testing.T, h http.Handler, question func() store.DesignDelivery) {
	q := question()
	note := strings.Repeat("x", 16*1024)
	body := fmt.Sprintf(`{"chat":%d,"source_turn_id":%d,"request_id":"boundary","answers":[{"option_id":"a","text":%q},{"option_id":"b","text":%q}]}`, q.ChatID, q.ID, note, note)
	designStatus(t, consolePost(h, "/design/choice/answer", body), 200, "")
	detail := designRead(t, h, fmt.Sprintf("/api/design/%d", q.ChatID))
	turns := detail["turns"].([]any)
	if len(turns) != 2 || turns[1].(map[string]any)["text"] != "方向: 수정 — "+note+"\n참고: 없음 — "+note {
		t.Fatal("32 KiB of notes must be accepted without counting labels", detail)
	}
}
