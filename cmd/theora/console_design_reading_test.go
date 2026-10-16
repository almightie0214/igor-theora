package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func readingTimeRows(t *testing.T) []consoleRow {
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 10, day, hour, minute, 0, 0, time.FixedZone("test", 9*60*60))
	}
	turns := []store.DesignTurn{
		{ID: 1, Text: "pending", CreatedAt: at(13, 23, 58)},
		{ID: 2, Text: "old failure", CreatedAt: at(13, 23, 59), Error: "failed"},
		{ID: 3, Text: "next day", CreatedAt: at(14, 0, 0), Answer: "done", AnsweredAt: at(14, 0, 1)},
		{ID: 4, Text: "stop", CreatedAt: at(14, 0, 2), Error: "사용자가 생성을 정지했습니다.", AnsweredAt: at(14, 0, 3)},
	}
	rows := []consoleRow{}
	for _, turn := range turns {
		row, err := designTurnRow(turn, false)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestConsoleDesignReadingTimes(t *testing.T) {
	body, err := json.Marshal(readingTimeRows(t))
	if err != nil {
		t.Fatal(err)
	}
	var rows []consoleRow
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows[:2] {
		if row["answered_at"] != "0001-01-01T00:00:00Z" {
			t.Fatalf("missing answer time API representation: %v", row)
		}
	}
	d := mustConsoleAsset(t, "design.js")
	local := consoleTextSection(t, d, "function localTime(", "const panelIcon=")
	requireConsoleSequence(t, local, "if(!at||String(at).startsWith('0001'))return null", "new Date(at)", "getFullYear()")
	thread := consoleTextSection(t, d, "function thread(", "function draftPanel(")
	requireConsoleSequence(t, thread, "const local=localTime(at);if(!local)return {divider:'',clock:''}", "day===local.day", "day=local.day", "<time datetime=")
}

func TestConsoleDesignReading(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	requireConsoleText(t, d, "scrollHeight-top-thread.clientHeight<40", "data-message=\"${t.id}:user\"", "data-message=\"${t.id}:answer\"", "getBoundingClientRect().bottom>edge", "position.key", "position.offset", "Math.max(0,Math.min(top,thread.scrollHeight-thread.clientHeight))")
	draw := consoleTextSection(t, d, "async function draw(", "function mountProgress(")
	requireConsoleSequence(t, draw, "await Promise.all", "if(!valid())return", "const sameChat=chatID===id&&!entering", "captureReading($('design-thread'))", "if(!sameChat) {\n   readingClose()", "root.innerHTML=", "updateContents(root,list,id,engine,valid,position,sameChat)", "mountProgress(root,engine,valid)", "else watchReading(root,position)")
	requireConsoleText(t, draw, "{bottom:true,top:0}", "if(!sameChat)", "progress.clear()", "paintContext()", "bindModels()")
	requireConsoleSequence(t, draw, "const logTops=", ".design-progress-log,.event-detail", "node.scrollTop", "put(root.querySelector('.design-messages'),content.messages)", "mountProgress(root,engine,valid)", "for(const {node,top} of logTops)node.scrollTop=top")
	watch := consoleTextSection(t, d, "function watchReading(", "function paintContext(")
	requireConsoleText(t, watch, "new ResizeObserver(adjust)", ".design-messages", ".design-input", "new MutationObserver(", "!thread.isConnected", "sizes.disconnect()", "leaving.disconnect()", "removeEventListener('scroll'", "removeEventListener('load'", "addEventListener('load',adjust,true)", "Math.abs(thread.scrollTop-readingApplied)<1", "reading=captureReading(thread)")
	for _, boundary := range [][2]string{
		{"function toggleDraft(open)", "async function draw("},
		{"function resizeText()", "function paintModels("},
		{"function paintFiles()", "function queueFiles("},
		{"function paintProgress(p)", "function progressActivity("},
	} {
		requireConsoleText(t, consoleTextSection(t, d, boundary[0], boundary[1]), "changeReading(")
	}
	apply := consoleTextSection(t, d, "function applyReading()", "function watchReading(")
	requireConsoleText(t, apply, "restoreReading(readingThread,reading)", "next.bottom=reading.bottom", "readingApplied=readingThread.scrollTop")
	load := consoleTextSection(t, d, "async function loadProgress(", "function progressClocks(")
	requireConsoleSequence(t, load, "progress.get(id)!==p", "changeReading(()=>{", "progressActivity(p,run.events)", "p.after=Math.max(p.after,drawLogRun(", "paintProgress(p)")
	if strings.Count(d, "thread.scrollTop=") != 1 {
		t.Fatal("external scroll is not owned by one correction")
	}
	requireConsoleText(t, d, "slot.replaceWith(p.node)", "p.runID!==t.run_id", "p.open=!p.open", "onclick=()=>changeReading(()=>{")
	requireConsoleText(t, d, "V.esc(chatTitle(c))", "const user=time(t.created_at),answer=time(t.answered_at)", "day===local.day", "${local.day}", "${local.clock}", "if(!at||String(at).startsWith('0001'))return null", "getFullYear()", "getMonth()+1", "getDate()", "getHours()", "getMinutes()")
	ctx := consoleTextSection(t, d, "function paintContext()", "function toggleDraft(")
	requireConsoleText(t, ctx, "settings?.roles.designer?.[0]", "selected.slice(0,colon)+'/'+selected.slice(colon+1)", "choice!==c.context_model", "다음 요청에서 확인", "c.context_turn", "c.context_model", "c?.context_used", "c?.context_window", "마지막 완료 요청")
	requireConsoleText(t, d, "측정값 없음", "창 크기 미확인", "if(!window)", "used/window*100")
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	if strings.Contains(send, "scrollTop") {
		t.Fatal("send forces a scroll jump")
	}
	requireConsoleText(t, send, "resizeText()")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, "height:100%;min-height:0", "#design-thread,.design-draft-body{flex:1;min-height:0;overflow:auto}", ".design-input{flex:none", "#design-thread{overflow-anchor:none;scroll-behavior:auto}", ".design-date{", "#design-thread time{")
}

// These pin the redraw/polling boundaries; actual DOM execution is recorded in design-chat-ui.md.
func TestConsoleDesignReadingRoleChanges(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	draw := consoleTextSection(t, d, "async function draw(", "function mountProgress(")
	requireConsoleSequence(t, draw, "id?get('/api/design/'+id):null,get('/api/settings')", "if(!valid())return", "if(config)settings=config", "if(!sameChat)", "selected=last?", "paintModels()", "paintContext();", "else watchReading")
}

func TestConsoleDesignProgressFinish(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	mount := consoleTextSection(t, d, "function mountProgress(", "function elapsed(")
	requireConsoleText(t, mount, "if((p.pending&&!pending)||t.stopping)p.final=true", "slot.replaceWith(p.node)", "if(pending||p.final||(!p.loaded&&p.runID))loadProgress(t.id,p)")
	load := consoleTextSection(t, d, "async function loadProgress(", "function progressClocks(")
	requireConsoleSequence(t, load, "for(const run of runs)", "drawLogRun(", "p.final=run.open", "p.loaded=true", "p.busy=false;progressClocks()")
	if strings.Count(load, "p.final=") != 1 {
		t.Fatal("only the actual run response can end final polling")
	}
}
