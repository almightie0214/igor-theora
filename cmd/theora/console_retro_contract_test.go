package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func caseConsoleRetroInbox(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	other, _ := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: other}})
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
	if n["kind"] != "retro" || n["id"] != "R7.1" || n["title"] != "카드 제목" || n["text"] != "문제 한 줄" {
		t.Fatal(n)
	}
	if _, present := n["source"]; present {
		t.Fatal("inbox includes card source", n)
	}
	checkRetroCardRead(t, dir, other, s, path, source)
	link := consoleData{}
	if err := consoleRetroInbox(&link, dir, "https://github.com/team/repo"); err != nil {
		t.Fatal(err)
	}
	if link.Inbox[0]["url"] != "https://github.com/team/repo/issues/9" {
		t.Fatal(link.Inbox)
	}
}

func checkRetroCardRead(t *testing.T, dir, other string, s *store.Store, path, source string) {
	h := designFresh(dir, s)
	// Read after the snapshot so consultation attaches the current file, not the old inbox copy.
	source += "\n최신 원문\n"
	writeTestFile(t, filepath.Join(path, "R7.1.md"), source)
	current := consoleProjectSources(dir).Sources[0].ID
	card := designRead(t, h, "/api/retro-card/R7.1?project="+current)
	data, err := base64.StdEncoding.DecodeString(card["source"].(string))
	if err != nil || string(data) != source || card["id"] != "R7.1" || len(card) != 2 {
		t.Fatal(card, err)
	}
	checkRetroChatAttachment(t, dir, s, consoleRow(card), source)
	foreignSource := strings.Replace(source, "최신 원문", "다른 프로젝트 원문", 1)
	writeTestFile(t, filepath.Join(other, ".theora", "retro", "cards", "R7.1.md"), foreignSource)
	foreign := consoleProjectSources(dir).Sources[1].ID
	foreignCard := designRead(t, h, "/api/retro-card/R7.1?project="+foreign)
	data, err = base64.StdEncoding.DecodeString(foreignCard["source"].(string))
	if err != nil || string(data) != foreignSource {
		t.Fatal("wrong card source", foreignCard, err)
	}
	for _, id := range []string{"R7.2", "R7.3", "R7.4", "R7.99"} {
		if out := consoleGetRequest(h, "/api/retro-card/"+id+"?project="+current); out.Code != 404 {
			t.Fatal(id, out.Code, out.Body)
		}
	}
	writeTestFile(t, filepath.Join(path, "R7.1.md"), strings.Replace(source, "status: open", "status: adopted", 1))
	if out := consoleGetRequest(h, "/api/retro-card/R7.1"); out.Code != 404 {
		t.Fatal("closed card remains readable", out.Code, out.Body)
	}
	writeTestFile(t, filepath.Join(path, "R7.1.md"), source)
}

func caseConsoleRetroRunNow(t *testing.T) {
	testHome(t)
	address, accepted := quotaListener(t)
	dir, s, _, h := writeConsoleWake(t, address)
	path := filepath.Join(dir, ".theora", "retro", "run-now")

	if r := consolePost(h, "/retro/run", `{}`); r.Code != 409 || !strings.Contains(r.Body.String(), "역할 미설정") {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	writeTestFile(t, settingsFileIn("theora.json"), `{"roles":{"retro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}},"retro":{"every":"off"}}`)
	if r := consolePost(h, "/retro/run", `{}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	awaitSignal(t, accepted)
	if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
		t.Fatal(data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	consoleRetroRunRow(t, s, graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask}, "retro", time.Now(), "running", "", "", 0)
	t.Run("running status", func(t *testing.T) {
		settings := designRead(t, h, "/api/settings")["retro"].(map[string]any)
		if settings["running"] != true || settings["next"] != nil || settings["configured"] != true {
			t.Fatal(settings)
		}
	})
	if r := consolePost(h, "/retro/run", `{}`); r.Code != 409 || !strings.Contains(r.Body.String(), "실행 중") {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if r := consolePost(h, "/retro/run", `{"extra":true}`); r.Code != 400 {
		t.Fatal(r.Code, r.Body)
	}
	select {
	case <-accepted:
		t.Fatal("rejected request woke engine")
	default:
	}
}

func caseConsoleRetroSettings(t *testing.T) {
	testHome(t)
	_, s, c, h := writeConsole(t)
	path := settingsFileIn("theora.json")
	original := `{"roles":{"implementer":{"provider":"codex","model":"custom","effort":"high"}},"tools":{"run_idle_timeout":"45m"}}`
	writeTestFile(t, path, original)
	settings := designRead(t, h, "/api/settings")
	retro := settings["retro"].(map[string]any)
	if retro["every"] != "1d" || retro["at"] != "09:00" || retro["next"] != nil || retro["configured"] != false {
		t.Fatal(retro)
	}
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	body := fmt.Sprintf(`{"revision":%q,"retro":{"every":"off","at":"23:45"}}`, settings["revision"])
	if r := consolePost(h, "/settings/retro", body); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/settings/retro", body); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	checkRetroSettingsFile(t, path, original)
	settings = designRead(t, h, "/api/settings")
	for _, retro := range []string{`{"every":"2d","at":"09:00"}`, `{"every":"1d","at":"9:00"}`, `{"every":"1d","at":"24:00"}`, `null`, `{"every":"off"}`, `{"every":"1d","at":"09:00","extra":true}`} {
		data := fmt.Sprintf(`{"revision":%q,"retro":%s}`, settings["revision"], retro)
		if r := consolePost(h, "/settings/retro", data); r.Code != 400 {
			t.Fatal(data, r.Code, r.Body)
		}
	}
	if wakes != 1 {
		t.Fatal("failed writes woke engine", wakes)
	}
	checkRetroSettingsFile(t, path, original)
	checkConsoleRetroNext(t, s)
	writeTestFile(t, path, `{"roles":{"retro":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}},"retro":{"every":"1d","at":"09:00"}}`)
	settings = designRead(t, h, "/api/settings")
	retro = settings["retro"].(map[string]any)
	if retro["configured"] != true || retro["next"] == nil || retro["last"].(map[string]any)["trigger"] != "now" {
		t.Fatal(retro)
	}
	for _, p := range []string{"/settings/retro", "/retro/run"} {
		req := httptest.NewRequest("POST", "http://localhost:1234"+p, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if r.Code != 403 {
			t.Fatal(p, r.Code)
		}
	}
}

func checkConsoleRetroNext(t *testing.T, s *store.Store) {
	now := time.Date(2026, 10, 12, 10, 30, 0, 0, time.Local)
	ref := graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask}
	id := consoleRetroRunRow(t, s, ref, "retro", now, "succeeded", "", `{"cards":[{},{}]}`, 0)
	slot := time.Date(2026, 10, 12, 9, 0, 0, 0, time.Local)
	payload, _ := json.Marshal(engine.RetroTrigger{Trigger: "schedule", Slot: slot})
	if err := s.AppendEvent(context.Background(), id, "note", string(payload), now); err != nil {
		t.Fatal(err)
	}
	settings, err := consoleRetroSettings(context.Background(), s, config.Retro{Every: "1d", At: "09:00"}, true, now.Add(time.Hour))
	if err != nil || !settings["next"].(time.Time).Equal(slot.AddDate(0, 0, 1)) {
		t.Fatal(settings, err)
	}
	last := settings["last"].(consoleRow)
	if last["trigger"] != "schedule" || last["cards"] != 2 || last["status"] != "succeeded" {
		t.Fatal(last)
	}
	failed := consoleRetroRunRow(t, s, ref, "retro", now.Add(2*time.Hour), "failed", graph.InternalError, `{}`, 0)
	if err := s.AppendEvent(context.Background(), failed, "note", `{"retro_trigger":"now"}`, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	settings, err = consoleRetroSettings(context.Background(), s, config.Retro{Every: "1d", At: "09:00"}, true, now.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	last = settings["last"].(consoleRow)
	if last["failure"] != graph.InternalError || last["trigger"] != "now" {
		t.Fatal(last)
	}
	if !settings["next"].(time.Time).Equal(slot.AddDate(0, 0, 1)) {
		t.Fatal(settings)
	}
}

func checkRetroChatAttachment(t *testing.T, dir string, s *store.Store, n consoleRow, source string) {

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

func checkRetroSettingsFile(t *testing.T, path, original string) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]json.RawMessage
	if err := json.Unmarshal([]byte(original), &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"roles", "tools"} {
		if string(before[key]) != string(after[key]) {
			t.Fatal("changed other key", key)
		}
	}
	cfg, err := config.ParseWith(path, []byte("{}"), []byte(readFileString(t, path)))
	if err != nil || cfg.Retro != (config.Retro{Every: "off", At: "23:45"}) {
		t.Fatal(cfg.Retro, err)
	}
}

func consoleRetroRunRow(t *testing.T, s *store.Store, ref graph.TaskRef, stage string, at time.Time, status string, failure graph.Failure, result string, input int) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if status != "running" {
		appendUsageRow(t, s, id, at, store.Usage{Input: input})
		if err := s.FinishRun(ctx, id, status, failure, result, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	return id
}
