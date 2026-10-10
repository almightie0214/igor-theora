package main

import (
	"strings"
	"testing"
)

// These checks inspect the embedded assets served by the console, not JS execution.
func TestConsoleTopBarQuiet(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	views := servedConsoleText(t, h, "/static/views.js")
	shown := consoleTextSection(t, views, "function releaseShown(", "function releaseElapsed(")
	requireConsoleSequence(t, shown,
		"if (!r || r.state === 'nothing_to_release') return false;",
		"if (r.state === 'running') return true;",
		"r.fix_status === 'open' || r.fix_status === 'blocked'",
		"age >= 0 && age < 24 * 60 * 60 * 1000")
	chip := consoleTextSection(t, views, "export function releaseChip(", "function releaseMark(")
	requireConsoleText(t, chip, "releaseShown(r, now) ? releasePhrase(r, project, now) : null")
	phrase := consoleTextSection(t, views, "export function releasePhrase(", "export function releaseChip(")
	requireConsoleText(t, phrase, "r.state === 'nothing_to_release'", "Release · 보낼 변경 없음 ·")
	card := consoleTextSection(t, views, "export function releaseCard(", "export function doneTable(")
	requireConsoleText(t, card, "const phrase = releasePhrase(r, project)", "esc(phrase.text)")
	if strings.Contains(card, "releaseShown") {
		t.Fatal("project release card must not use the top bar visibility rule")
	}
	js := servedConsoleText(t, h, "/static/console.js")
	header := consoleTextSection(t, js, "function header(", "function paintInbox(")
	requireConsoleSequence(t, header,
		"$('engine').hidden=e.state==='running' && !e.restarting;",
		"$('engine').innerHTML=$('engine').hidden?'':",
		"const ctrl=`title=\"${tip} · UI를 띄운 터미널의 Ctrl+C는 엔진에도 전달됩니다.\"`",
		"V.actionButton(label,action,attrs)")
	requireConsoleText(t, header, "revision ${V.esc(e.revision)}", "UI ${V.esc(e.ui_revision)}", "restarts ${e.restarts}", "last exit ${e.last_exit}", "pid ${e.pid||'—'}", "e.restarting?'재시작 중':e.state", "+ctrl+")
	if strings.Contains(header, "eng-label\" title=") {
		t.Fatal("revision title remains on the status label")
	}
}

func TestConsoleEngineActionWaits(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	js := servedConsoleText(t, h, "/static/console.js")
	target := consoleTextSection(t, js, "function engineReached(", "function engineProgress(")
	requireConsoleText(t, target, "action==='engine-start'?engine.state==='running' && !engine.restarting:engine.state==='stopped'")
	if strings.Count(js, "engine.state==='running' && !engine.restarting") != 1 {
		t.Fatal("engine target decision must have one definition")
	}
	progress := consoleTextSection(t, js, "function engineProgress(", "function waitEngine(")
	// Both reaching the target and expiring pass the same cleanup; neither may
	// leave the pending button or the one-second polling active.
	requireConsoleSequence(t, progress,
		"const pending=state.enginePending", "if(!pending)return;",
		"const reached=engineReached(pending.action,engine)",
		"if(!reached && Date.now()<pending.until)return;",
		"clearInterval(state.engineTimer);state.engineTimer=null;state.enginePending=null;",
		"if(!reached)$('notice').textContent='엔진 상태가 아직 바뀌지 않았습니다'")
	wait := consoleTextSection(t, js, "function waitEngine(", "function header(")
	requireConsoleSequence(t, wait,
		"state.enginePending={action,until:Date.now()+30000}",
		"let busy=false;", "state.engineTimer=setInterval(async()=>{", "if(!state.enginePending)return;",
		"if(Date.now()>=state.enginePending.until){header(state.snapshot);return;}",
		"if(busy)return;", "busy=true;", "try{await refresh();}finally{busy=false;}", "},1000)", "header(state.snapshot)")
	header := consoleTextSection(t, js, "function header(", "function paintInbox(")
	requireConsoleSequence(t, header, "engineProgress(e)", "const pending=state.enginePending", "const action=pending?pending.action", "const label=pending?", "pending?' disabled aria-busy=\"true\"':'", "V.actionButton(label,action,attrs)")
	requireConsoleText(t, header, "action==='engine-start'?'시작 중…':'정지 중…'")
	write := consoleTextSection(t, js, "async function writeAction(", "async function sendAction(")
	requireConsoleSequence(t, write,
		"const engineAction=action==='engine-start'||action==='engine-stop'",
		"if(engineAction && state.enginePending)return;", "await sendAction(action,button)",
		"if(engineAction)waitEngine(action);",
		"else if(!result?.url)$('notice').textContent=action==='ui-restart'?'UI 재시작 중…':'저장되었습니다.';",
		"await refresh(action.startsWith('provider-')||action.startsWith('telegram-')||action.startsWith('judge-'))",
		"catch(error)", "fail(error)", "button.disabled=engineAction && !!state.enginePending")
	refresh := consoleTextSection(t, js, "async function refresh(", "function revealDetail(")
	requireConsoleSequence(t, refresh, "get('/api/snapshot')", "if (serial!==state.serial) return;", "state.snapshot=snapshot", "header(snapshot)")
	requireConsoleText(t, js, "events.addEventListener('engine',()=>refresh())", "events.addEventListener('changed',()=>refresh())")
}

func TestConsoleAccountQuotaColumns(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	js := servedConsoleText(t, h, "/static/console.js")
	initial := consoleTextSection(t, js, "const state =", "const route =")
	requireConsoleText(t, initial, "usage:'goal'")
	requireConsoleText(t, js, "'/usage':'usage'", "'/usage-view':'usage'", "state.usage=tab.dataset.usage", "get('/api/usage?by='+state.usage)", "V.usageSummary(data.total)",
		"V.quotaCells(state.quotas.find(q=>q.key===row.dataset.account),state.settings?.credits)", "row.querySelector('.quota-use').innerHTML=use", "accountQuotas();scrollReleaseCard();")
	requireConsoleSequence(t, js, "if(state.models)state.settings.models=state.models;", "$('content').innerHTML=V.settings(data,route.split('/')[2]||'accounts');", "accountQuotas();")
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "<th>계정</th><th>사용량</th><th>리셋</th><th>상세</th><th>동작</th>", `</td><td class="quota-use"></td><td class="quota-reset"></td><td>${accountBadge(a)}`, `colspan="5"`, `<div class="provider-scroll">`, "}).join('')+'</div>';")
	css := servedConsoleText(t, h, "/static/console.css")
	requireConsoleText(t, css, ".provider-scroll{overflow-x:auto}", ".provider-scroll>*{min-width:880px}", ".provider-table .quota-line small{min-width:0;overflow:hidden;text-overflow:ellipsis}")
	requireConsoleText(t, views, "<strong>${Math.round(w.used_percent)}%</strong>")
	for _, gone := range []string{"계정별", "accountUsage", "accountPanel", "data-usage-account", "state.account"} {
		if strings.Contains(js+views, gone) {
			t.Fatal("account usage tab remains:", gone)
		}
	}
}

func TestRoleGridTwoColumns(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	css := servedConsoleText(t, h, "/static/console.css")
	body := consoleTextSection(t, css, ".settings-body{", "}")
	requireConsoleText(t, body, "container-type:inline-size")
	base := consoleTextSection(t, css, ".role-grid{", "}")
	requireConsoleText(t, base, "display:grid", "grid-template-columns:1fr", "max-width:560px")
	wide := consoleTextSection(t, css, "@container (width >= 900px){", "\n@container (width < 900px)")
	requireConsoleText(t, wide, ".role-grid{display:flex;flex-direction:row;max-width:1136px;gap:16px;align-items:flex-start}", ".role-col{display:flex;flex-direction:column;gap:16px;flex:1 1 0;min-width:0}")
	views := servedConsoleText(t, h, "/static/views.js")
	roles := consoleTextSection(t, views, "export function roleCards(", "export function telegramState(")
	requireConsoleText(t, roles, "for(const name of offRoles)(height(left)<=height(right)?left:right).push(name)", "column.map(card)")
}

func TestConsoleAccountDragOnly(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	views := servedConsoleText(t, h, "/static/views.js")
	js := servedConsoleText(t, h, "/static/console.js")
	css := servedConsoleText(t, h, "/static/console.css")
	for _, gone := range []string{"provider-order", "data-step", "rolePointer", "finishRoleDrag", "role-ghost", "role-placeholder"} {
		if strings.Contains(views+js+css, gone) {
			t.Fatal("old reorder path remains:", gone)
		}
	}
	requireConsoleText(t, js, "if(state.settingsBusy || state.dragging)return;", "if(!changed && !discard && state.settingsDirty)refresh();",
		"accountOrders.set(d.entry.dataset.provider,", "if(accountOrderBusy)return;", "while(accountOrders.size)", "accountOrders.delete(provider);", "finally{accountOrderBusy=false;}")
	requireConsoleSequence(t, js, "if(state.settingsBusy || state.dragging)return;", "const data=await get('/api/settings');", "if(settingsSerial!==state.settingsSerial)return;", "if(state.dragging){state.settingsDirty=true;return;}", "$('content').innerHTML=V.settings(data,route.split('/')[2]||'accounts');", "state.settingsDirty=false;")
	requireConsoleText(t, js, "table.className='provider-table drag-ghost'", "cell.style.width=entry.children[i].getBoundingClientRect().width+'px'")
	requireConsoleText(t, css, ".provider-table tr[data-account]{cursor:grab;touch-action:none;user-select:none}", ".provider-table th:nth-child(3){width:250px}", ".reset-line{white-space:nowrap")
}
