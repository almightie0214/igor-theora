package main

import (
	"strings"
	"testing"
)

func TestConsoleDesignControls(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	compose := consoleTextSection(t, d, "function composer()", "function chatBadge(")
	requireConsoleSequence(t, compose, `class="design-compose-entry"`, `id="design-attach"`, `id="design-text"`, `id="design-send"`, `class="design-compose-tools"`, `class="design-model-tools"`, `id="design-fast"`, `id="design-model"`, `id="design-model-search"`, `id="design-model-list"`, `id="design-effort"`, `id="design-reasoning"`)
	requireConsoleText(t, compose, `aria-haspopup="listbox"`, `role="combobox"`, `role="listbox"`, `type="range" min="0" step="1"`, `aria-describedby="design-fast-note"`)
	draw := consoleTextSection(t, d, "async function draw(", "function mountProgress(")
	requireConsoleText(t, draw, "paintSend()", "onclick=()=>pendingTurn()&&!hasDraft()&&!editor?.retry&&!editor?.editing?stop():send()", "event.key==='Enter'&&(event.ctrlKey||!event.shiftKey)", "event.preventDefault();send()", "mountProgress(root,engine,valid)")
	if strings.Contains(draw, "event.preventDefault();stop()") || strings.Contains(d, "design-draft-close") {
		t.Fatal("keyboard stop or removed panel close is wired")
	}
	state := consoleTextSection(t, d, "const pendingTurn=", "async function send()")
	requireConsoleSequence(t, state, "filter(t=>!t.answer&&!t.error)", "if(run)return turns.find(t=>t.run_id===run)", "turns.find(t=>t.delivery==='running')", "turns.find(t=>t.delivery==='ready'||!t.delivery)")
	requireConsoleText(t, state, "data?.chat.stopping", "stopTarget.chat===data?.chat.id", "button.disabled=sending||!!accepted||stopWaiting()", "busy?'생성 정지':'보내기 (Ctrl+Enter)'", "'생성 정리 중'", "button.setAttribute('aria-label',stopWaiting()?", "V.icons[busy?'square':'send']")
	stop := consoleTextSection(t, d, "async function stop()", "async function send()")
	requireConsoleSequence(t, stop, "const turn=pendingTurn(),chat=data?.chat.id", "if(!turn||!chat||sending||stopWaiting()||data.chat.goal_id)return", "const target={chat,turn:turn.id}", "stopping=true;paintSend()", "await post('/design/stop',target)", "if(result.status===200)stopTarget=target", "await reload()", "finally{stopping=false;paintSend();}")
	requireConsoleText(t, draw, "stopTarget&&stopTarget.chat===data?.chat.id", "t.id===stopTarget.turn&&!t.answer&&!t.error", "stopTarget=null")
	requireConsoleText(t, stop, "fileError=result.error;paintFiles()", "catch(error){fail(error);}")
	if strings.Contains(stop, "files=[]") || strings.Contains(stop, "input.value=") || strings.Contains(stop, "/run/control") || strings.Contains(stop, "/engine/stop") {
		t.Fatal("turn stop clears composer or stops global execution")
	}
	send := consoleTextSection(t, d, "async function send()", "return {draw}")
	requireConsoleSequence(t, send, "if(sending || stopWaiting() || data?.chat.pending_choice || data?.chat.goal_id)return", "const choice=", "sending=true;paintSend()", "await adding", "post('/design/send',request.payload)", "if(result.status!==200)", "fileError=result.error;paintFiles();return;}", "files=files.filter(f=>!request.files.includes(f))", "input.value=''", "finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}")
	requireConsoleText(t, send, "!text.trim()", "new TextEncoder().encode(text).length>32768", "catch(error){if(currentEditor(e)){fileError=accepted?'메시지는 수용됨 · 저장 상태를 다시 불러오세요':'전송 결과 미확인 · 같은 요청을 재전송하세요';paintFiles();fail(error);}}")
	// Registration now uses the next chat message, never a button or dialog.
	for _, removed := range []string{"design-register", "function confirm()", "dialog.showModal()", "post('/design/register'"} {
		if strings.Contains(d, removed) {
			t.Fatalf("registration wiring remains: %s", removed)
		}
	}
	requireConsoleText(t, d, "post('/design/send',request.payload)", "slot.replaceWith(p.node)", "p.open=!p.open", "if(pending||p.final||(!p.loaded&&p.runID))loadProgress(t.id,p)", "p.pending||p.final||(p.open&&!p.loaded)")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, ".design-compose-entry{display:flex;align-items:flex-end", "#design-text{display:block;flex:1;min-width:0", "max-height:140px", ".design-compose-tools{display:flex;align-items:center;flex-wrap:wrap", ".design-model-tools{display:flex;align-items:center;justify-content:flex-end;flex-wrap:wrap", "margin-left:auto;min-width:0;max-width:100%", "#design-model{width:clamp(80px,24vw,240px)}", "overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:12px", ".design-file span{min-width:0}", ".design-file button{flex:none}", ".design-layout button,.design-layout select{border:0;background:transparent}", ".design-layout button:not(:disabled):hover", "#design-text:focus-visible{outline:2px solid var(--accent);outline-offset:2px}", ".design-layout button:focus-visible,.design-layout select:focus-visible{outline:2px solid var(--accent)")
	if strings.Contains(css, "#design-model{flex:1}") {
		t.Fatal("model select still fills composer width")
	}
}

func TestConsoleDesignPanel(t *testing.T) {
	d := mustConsoleAsset(t, "design.js")
	panel := consoleTextSection(t, d, "function draftPanel(", "// One console")
	requireConsoleText(t, panel, `class="panel-tabs"`, `aria-label="초안 보기"`, `aria-pressed="${tab===k}"`, `class="${tab===k?'active':''}"`, `['design','설계']`, `['tasks','Task']`, `['json','JSON']`, `id="design-copy"`)
	requireConsoleSequence(t, panel, `class="design-draft-heading"`, `class="panel-tabs"`, `class="design-draft-body"`)
	draw := consoleTextSection(t, d, "async function draw(", "function mountProgress(")
	requireConsoleSequence(t, draw, "root.innerHTML=", `class="design-layout`, `id="design-draft-toggle"`, `class="design-list"`, `class="design-conversation"`, `class="design-draft"`)
	requireConsoleText(t, draw, "toggleDraft(!draftOpen())", "tab=button.dataset.draftTab;reload()", "navigator.clipboard.writeText(JSON.stringify(data.draft,null,2)).catch(fail)")
	requireConsoleText(t, d, "localStorage.getItem('theora.design.draft')", "localStorage.setItem('theora.design.draft',draftState)", "value==='open'||value==='closed'", "draftState==='open':!!data?.draft")
	toggle := consoleTextSection(t, d, "function toggleDraft(", "async function draw(")
	requireConsoleText(t, toggle, "classList.toggle('draft-closed',!open)", "toggleAttribute('hidden',!open)", "setAttribute('aria-expanded',String(open))", "setAttribute('aria-label',button.title)")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, ".design-layout{", "position:relative", "#design-draft-toggle{position:absolute;top:12px;right:12px;z-index:4}", ".design-draft-heading{flex:none;padding:23px 54px 0 23px}", "padding:12px 54px 12px 12px", "padding-right:54px", ".design-draft{position:absolute;inset:0 0 0 auto;width:100%;z-index:3}")
	if strings.Count(d, `id="design-draft-toggle"`) != 1 || strings.Contains(css, "#design-draft-toggle{margin-left") {
		t.Fatal("panel toggle is duplicated or tied to conversation width")
	}
}
