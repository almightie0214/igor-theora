package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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

func TestConsoleRetroMetricsAPI(t *testing.T) {
	t.Parallel()
	_, s, _, h := writeConsole(t)
	ref := seedTask(t, s)
	now := time.Now()
	var ids []int64
	for i, age := range []time.Duration{12 * time.Hour, 2 * 24 * time.Hour, 10 * 24 * time.Hour} {
		id := consoleRetroRunRow(t, s, ref, "implement", now.Add(-age), "succeeded", "", "{}", (i+1)*1000000)
		ids = append(ids, id)
	}
	reserved := consoleRetroRunRow(t, s, graph.TaskRef{GoalID: store.RetroGoal, ID: store.RetroTask}, "retro", now.Add(-time.Hour), "failed", graph.InternalError, "{}", 4000000)
	for i, since := range []string{"1d", "7d", "30d"} {
		r := consoleStatus(t, h, "GET", "/api/retro/metrics?since="+since, "")
		var got struct {
			store.Metrics
			Links map[int64]string `json:"run_links"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil || r.Code != 200 {
			t.Fatal(r.Code, r.Body, err)
		}
		want, err := s.RetroMetrics(context.Background(), got.Since, got.Until, []string{"docs/"})
		if err != nil || !reflect.DeepEqual(got.Metrics, want) {
			t.Fatal("metrics differ", got, want, err)
		}
		if got.Until.Sub(got.Since) != time.Duration([]int{1, 7, 30}[i])*24*time.Hour || got.Values["tokens_m@implement"].Value != []float64{1, 3, 6}[i] {
			t.Fatal(since, got)
		}
		if got.Links[ids[0]] != fmt.Sprintf("/task/g/t?run=%d", ids[0]) || got.Links[reserved] != "" {
			t.Fatal(got.Links)
		}
	}
	for _, since := range []string{"", "3d", "36h", "0", "7D"} {
		r := consoleStatus(t, h, "GET", "/api/retro/metrics?since="+since, "")
		if r.Code != 400 {
			t.Fatal(since, r.Code, r.Body)
		}
	}
	r := consoleStatus(t, h, "GET", "/ops", "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `title="운영" href="/ops"`) {
		t.Fatal(r.Code, r.Body)
	}
	views := mustConsoleAsset(t, "views.js")
	requireConsoleText(t, views, "Task (상위 10)", "ready 대기", "대기 구간", "리뷰 반복", "flake 후보", "병합", "보조 run", "기간 안 기록 없음", "data.run_links?.[id]")
}

func consoleRetroRunRow(t *testing.T, s *store.Store, ref graph.TaskRef, stage string, at time.Time, status string, failure graph.Failure, result string, input int) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: stage, StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if status != "running" {
		if err := s.FinishRun(ctx, id, status, failure, result, store.Usage{Input: input}, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestConsoleRetroSettings(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	original := `{"roles":{"implementer":{"model":"custom"}},"tools":{"run_allow":[["go"]]}}`
	writeTestFile(t, path, original)
	settings := designRead(t, h, "/api/settings")
	retro := settings["retro"].(map[string]any)
	if retro["every"] != "1d" || retro["at"] != "09:00" || retro["next"] != nil || retro["configured"] != false {
		t.Fatal(retro)
	}
	wakes := 0
	c.wakeSettings = func(string) { wakes++ }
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
	writeTestFile(t, path, `{"roles":{"retro":{}},"retro":{"every":"1d","at":"09:00"}}`)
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
	cfg, err := config.Load(path)
	if err != nil || cfg.Retro != (config.Retro{Every: "off", At: "23:45"}) {
		t.Fatal(cfg.Retro, err)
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

func TestConsoleRetroRunNow(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "retro", "run-now")
	if r := consolePost(h, "/retro/run", `{}`); r.Code != 409 || !strings.Contains(r.Body.String(), "역할 미설정") {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), `{"roles":{"retro":{}},"retro":{"every":"off"}}`)
	address, accepted := quotaListener(t)
	c.wake = address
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
	// The UI sends the action through the JSON write boundary, even when off.
	requireConsoleText(t, mustConsoleAsset(t, "console.js"), "if(action==='retro-run')return post('/retro/run',{})", "updateRetroStatus(data.retro)", "autosave('retro')")
	requireConsoleText(t, mustConsoleAsset(t, "views.js"), "자가개선", "역할 미설정", "지금 한 번 실행", "data-retro=\"every\"", "data-retro=\"at\"")
}

func TestConsoleTaskRunQuery(t *testing.T) {
	t.Parallel()
	_, s, _, h := writeConsole(t)
	ref := seedTask(t, s)
	id := consoleRetroRunRow(t, s, ref, "gate", time.Now().Add(-time.Hour), "running", "", "", 0)
	output := "--- FAIL: TestGateEvidence\n" + strings.Repeat("failure output\n", 30)
	payload, err := json.Marshal(map[string]string{"gate_failed": output})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(context.Background(), id, "note", string(payload), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "failed", graph.GateFailed, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	page := consoleStatus(t, h, "GET", fmt.Sprintf("/task/g/t?run=%d", id), "")
	if page.Code != http.StatusOK || page.Body.String() != consoleIndex(t) {
		t.Fatal(page.Code, page.Body)
	}
	t.Run("expandable failure event", func(t *testing.T) {
		log := consoleStatus(t, h, "GET", fmt.Sprintf("/api/log/g/t?run=%d", id), "")
		var rows []struct {
			Run    int64
			Open   bool
			Events []struct {
				Seq   int64
				More  bool
				Label string
			}
		}
		if err := json.Unmarshal(log.Body.Bytes(), &rows); err != nil || log.Code != 200 || len(rows) != 1 || rows[0].Run != id || rows[0].Open || len(rows[0].Events) != 1 || !rows[0].Events[0].More || rows[0].Events[0].Label != "gate_failed" {
			t.Fatal(log.Code, log.Body, err)
		}
		// The focus path fetches the full body, not the truncated summary.
		// Browser execution is an operational check.
		body := consoleStatus(t, h, "GET", fmt.Sprintf("/api/log/g/t?event=%d", rows[0].Events[0].Seq), "")
		var detail struct{ Text string }
		if err := json.Unmarshal(body.Body.Bytes(), &detail); err != nil || body.Code != 200 {
			t.Fatal(body.Code, body.Body, err)
		}
		var full map[string]string
		if err := json.Unmarshal([]byte(detail.Text), &full); err != nil || full["gate_failed"] != output {
			t.Fatal(detail.Text, err)
		}
	})
	js := mustConsoleAsset(t, "console.js")
	requireConsoleText(t, js, "new URLSearchParams(location.search).get('run')", "state.selected!==key || state.runFocus", "(!url.search || taskRunLink(url) || ['/tasks','/done','/projects'].includes(url.pathname) || url.pathname.startsWith('/task/'))", "navigate(url.pathname+url.search)")
	open := consoleTextSection(t, js, "async function openTask", "function taskFacts")
	requireConsoleText(t, open, "if(state.runFocus){detailTab('log');$('raw').setAttribute('aria-pressed','false')", "await loadLog()")
	load := consoleTextSection(t, js, "async function loadLog", "function drawLogRun")
	requireConsoleText(t, load, "drawLogRun(section,run,key)", "focusTaskRun(box)", "serial!==state.logSerial")
	focus := consoleTextSection(t, js, "function focusTaskRun", "function updateRetroStatus")
	requireConsoleSequence(t, focus, "if(!state.runFocus)return", "$('log-run-'+state.runFocus)", "box.contains(section)", "detailTab('log')", `for(const line of section.querySelectorAll('.event[aria-expanded="false"]'))toggleEventDetail(line)`, "section.scrollIntoView({block:'center'})", "state.runFocus=''")
	row := consoleTextSection(t, js, "function drawLogRow", "function toggleEventDetail")
	requireConsoleText(t, row, "line.className='event'", "if(e.more)", "line.setAttribute('aria-expanded','false')", "toggleEventDetail(line)")
	toggle := consoleTextSection(t, js, "function toggleEventDetail", "async function appendEventDetail")
	requireConsoleSequence(t, toggle, "line.setAttribute('aria-expanded',String(expanded))", "detail.className='event-detail'", "detail.hidden=!expanded", "if(expanded)for(const seq of line.logData.seqs)appendEventDetail(line,seq)")
	fetch := consoleTextSection(t, js, "async function appendEventDetail", "function paintEventBody")
	requireConsoleText(t, fetch, "get(taskReadPath('/api/log/',data.key)+'&event='+seq)", "paintEventBody(part,body")
}

func checkRetroChatWiring(t *testing.T) {
	js := mustConsoleAsset(t, "console.js")
	paint := consoleTextSection(t, js, "function paintInbox", "\nfunction ")
	requireConsoleSequence(t, paint,
		"if (n.kind==='retro') return `<button class=\"inbox-item\" data-action=\"design-chat\" data-card=\"${V.esc(n.id)}\">${text}</button>`",
		"if (n.kind==='structure') return `<button class=\"inbox-item\" data-action=\"design-chat\" data-card=\"${V.esc(n.id)}\">${text}</button>`",
		"if (n.task)", "data-task=", "if (n.kind==='auth_paused')", "if (n.url && /^https?:")
	for _, part := range []string{">설계 상담</button>", "issue 사본"} {
		if strings.Contains(paint, part) {
			t.Fatal("unexpected nested card control", part)
		}
	}
	send := consoleTextSection(t, js, "async function sendAction", "\ndocument.addEventListener('click'")
	requireConsoleSequence(t, send,
		"if(action==='design-chat')",
		"(n.kind==='retro'||n.kind==='structure')&&n.id===button.dataset.card",
		"if(!card)throw new Error('카드가 더 이상 열려 있지 않습니다.')",
		"card.kind==='retro'",
		"post('/design/send',{chat:0,text:`retro 카드 ${card.id}를 상담하자`,attachments:[{name:card.id+'.md',mime:'text/plain',data:card.source}]})",
		"post('/design/send',{chat:0,text:`구조 검토 카드(${card.text}, T-${card.seq} 착륙)를 상담하자`})",
		"if(result.status!==200)throw new Error(result.error||'설계 상담을 열지 못했습니다.')",
		"$('inbox').hidden=true", "navigate('/design/'+result.chat)")
	if strings.Contains(send, "action==='retro-chat'") {
		t.Fatal("old card action remains")
	}
}
