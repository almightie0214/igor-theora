package main

import (
	"strings"
	"testing"
)

func TestConsoleDesignReading(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	requireConsoleText(t, d, "scrollHeight-top-thread.clientHeight<40", "data-message=\"${t.id}:user\"", "data-message=\"${t.id}:answer\"", "getBoundingClientRect().bottom>edge", "position.key", "position.offset", "Math.max(0,Math.min(top,thread.scrollHeight-thread.clientHeight))")
	draw := consoleTextSection(t, d, "async function draw(", "function mountProgress(")
	requireConsoleSequence(t, draw, "await Promise.all", "if(!valid())return", "const sameChat=chatID===id&&!entering", "$('design-text')?.value", "captureReading($('design-thread'))", "readingClose()", "root.innerHTML=", "$('design-text').value=text", "mountProgress(root,engine,valid)", "watchReading(root,position)")
	requireConsoleText(t, draw, "{bottom:true,top:0}", "if(chatID!==id)", "progress.clear()", "paintContext()", "paintEffort();paintContext()")
	requireConsoleSequence(t, draw, "const logTops=", ".design-progress-log,.event-detail", "node.scrollTop", "root.innerHTML=", "mountProgress(root,engine,valid)", "for(const {node,top} of logTops)node.scrollTop=top")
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
	requireConsoleText(t, d, "V.esc(chatTitle(c))", "const user=time(t.created_at),answer=time(t.answered_at)", "day===local.day", "${local.day}", "${local.clock}", "if(!at)return null", "getFullYear()", "getMonth()+1", "getDate()", "getHours()", "getMinutes()")
	ctx := consoleTextSection(t, d, "function paintContext()", "function toggleDraft(")
	requireConsoleText(t, ctx, "settings?.roles.designer?.[0]", "selected.slice(0,colon)+'/'+selected.slice(colon+1)", "choice!==c.context_model", "다음 요청에서 확인", "c.context_turn", "c.context_model", "c?.context_used", "c?.context_window", "마지막 완료 요청")
	requireConsoleText(t, d, "측정값 없음", "창 크기 미확인", "if(!window)", "used/window*100")
	send := consoleTextSection(t, d, "async function send()", "function confirm()")
	if strings.Contains(send, "scrollTop") {
		t.Fatal("send forces a scroll jump")
	}
	requireConsoleText(t, send, "resizeText()")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, "height:100%;min-height:0", "#design-thread,.design-draft-body{flex:1;min-height:0;overflow:auto}", ".design-input{flex:none", "#design-thread{overflow-anchor:none;scroll-behavior:auto}", ".design-date{", "#design-thread time{")
}
