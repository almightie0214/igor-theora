package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleRetroInbox(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	source := "status: open\nissue: 9\nsynced:\nnotified:\ngoal:\nreason:\n---\n# 카드 제목\n**문제.** 문제 한 줄\n**개선.** 개선\n**효과.** 효과\n"
	path := filepath.Join(dir, ".theora", "retro", "cards")
	writeTestFile(t, filepath.Join(path, "R7.1.md"), source)
	writeTestFile(t, filepath.Join(path, "R7.2.md"), strings.Replace(source, "status: open", "status: dropped", 1))
	writeTestFile(t, filepath.Join(path, "R7.3.md"), strings.Replace(source, "status: open", "status: adopted", 1))
	writeTestFile(t, filepath.Join(path, "R7.4.md"), source+strings.Repeat("a", 64<<10))
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil || len(d.Inbox) != 1 {
		t.Fatal(d.Inbox, err)
	}
	n := d.Inbox[0]
	if n["kind"] != "retro" || n["id"] != "R7.1" || n["title"] != "카드 제목" || n["text"] != "문제 한 줄" || string(n["source"].([]byte)) != source {
		t.Fatal(n)
	}
	link := consoleData{}
	if err := consoleRetroInbox(&link, dir, "https://github.com/team/repo"); err != nil {
		t.Fatal(err)
	}
	if link.Inbox[0]["url"] != "https://github.com/team/repo/issues/9" {
		t.Fatal(link.Inbox)
	}
	checkRetroChatAttachment(t, dir, s, n, source)
	checkRetroChatWiring(t)
}

func checkRetroChatAttachment(t *testing.T, dir string, s *store.Store, n consoleRow, source string) {
	// JSON transports []byte as base64, as consumed by POST /design/send.
	data, err := json.Marshal(consoleRow{"chat": 0, "text": "retro 카드 R7.1를 상담하자", "attachments": []consoleRow{{"name": "R7.1.md", "mime": "text/plain", "data": n["source"]}}})
	if err != nil {
		t.Fatal(err)
	}
	h := designFresh(dir, s)
	r := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "http://localhost:1234/design/send", strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://localhost:1234")
	h.ServeHTTP(r, req)
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	var result struct {
		Chat int64 `json:"chat"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	_, turns, err := s.DesignChat(context.Background(), result.Chat)
	if err != nil || len(turns) != 1 || turns[0].Text != "retro 카드 R7.1를 상담하자" || len(turns[0].Attachments) != 1 {
		t.Fatal(turns, err)
	}
	attachment, err := s.DesignAttachmentData(context.Background(), turns[0].Attachments[0].ID)
	if err != nil || string(attachment.Data) != source || attachment.Mime != "text/plain" {
		t.Fatal(attachment, err)
	}
}

func checkRetroChatWiring(t *testing.T) {
	script, err := consoleFiles.ReadFile("console/console.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"retro:'🔁 자가개선'", "n.kind==='retro'", "data-action=\"retro-chat\"", "설계 상담", "post('/design/send',{chat:0,text:`retro 카드 ${card.id}를 상담하자`", "name:card.id+'.md',mime:'text/plain',data:card.source", "if(result.status!==200)throw", "navigate('/design/'+result.chat)"} {
		if !strings.Contains(string(script), part) {
			t.Fatal(fmt.Sprintf("missing UI wiring: %s", part))
		}
	}
}
