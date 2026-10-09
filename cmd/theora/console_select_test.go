package main

import (
	"strings"
	"testing"
)

func selectAssets(t *testing.T) (string, string, string) {
	_, _, _, h := writeConsole(t)
	return servedConsoleText(t, h, "/static/views.js"), servedConsoleText(t, h, "/static/console.js"), servedConsoleText(t, h, "/static/console.css")
}

func TestConsoleRoleSelectOnly(t *testing.T) {
	views, js, _ := selectAssets(t)
	for _, banned := range []string{"save-roles", `name="provider"`, `<input name="model"`, "datalist", "rolesDirty"} {
		if strings.Contains(views+js, banned) {
			t.Fatal("obsolete model editor:", banned)
		}
	}
	entry := consoleTextSection(t, views, "export function roleEntry(", "export function roleCards(")
	requireConsoleText(t, entry, `<select name="model">`, "modelOptions(name,value,models,shown,configured)", "r.provider+':'+r.model")
	options := consoleTextSection(t, views, "export function modelOptions(", "export function shownModelsCard(")
	requireConsoleText(t, options, "['codex','claude','xai']", `<optgroup label="${providerName(provider)}">`, "esc(provider+':'+m.id)", "esc(m.id)", "m.listed?'':' (목록에 없음)'", "name==='babysitter'?'끄기':'모델 선택'", `<option value=""`)
	requireConsoleText(t, views, "codex:'Codex',claude:'Claude',xai:'xAI'")
	selected := consoleTextSection(t, js, "function selectedModel(", "function bindRoleEntries(")
	requireConsoleText(t, selected, "value.indexOf(':')", "provider:value.slice(0,colon),model:value.slice(colon+1)")
	requireConsoleText(t, js, "entry.querySelector('.model-name small').textContent=r.provider", "fast.disabled=provider!=='codex'", "claude:['low','medium','high']", "xai:['low','high']")
}

func TestConsoleRolesAutosave(t *testing.T) {
	_, js, _ := selectAssets(t)
	bind := consoleTextSection(t, js, "function bindRoleEntries(", "function roleBadges(")
	requireConsoleText(t, bind, "select.onchange=", "if(card.dataset.role==='babysitter' && !select.value){offBabysitter(card);return;}", "['fast','context_tokens']", ".onchange=()=>roleChanged(card)")
	effort := consoleTextSection(t, js, "function roleEffort(", "function roleModelChoices(")
	requireConsoleText(t, effort, "range.onchange=()=>roleChanged(entry.closest('.role'))")
	input := consoleTextSection(t, effort, "range.oninput=", "range.onchange=")
	if strings.Contains(input, "roleChanged") || strings.Contains(input, "autosave") {
		t.Fatal("slider input writes")
	}
	edit := consoleTextSection(t, js, "function editRole(", "function roleEffort(")
	requireConsoleText(t, edit, "role-up", "role-down", "role-delete", "if(action==='role-add')", "return;}", "roleChanged(card)")
	queue := consoleTextSection(t, js, "function autosave(", "function validRoles(")
	requireConsoleSequence(t, queue, "state.saveQueue.add(kind)", "clearTimeout(state.saveTimer)", "if(state.dragging)return", "state.saveTimer=setTimeout(", "flushSettings();},300)")
	send := consoleTextSection(t, js, "async function flushSettings(", "function settingsError(")
	requireConsoleSequence(t, send, "if(state.dragging || state.saveBusy || !state.saveQueue.size)return", "state.saveQueue.delete(kind)", "if(kind==='roles'&&!validRoles())", "roles:readRoles()", "state.saveBusy=true", "await post('/settings/'+kind,{revision:state.settings.revision,...payload})")
	success := consoleTextSection(t, send, "if(result.status===200)", "else if(result.status===409)")
	requireConsoleSequence(t, success, "state.settings.revision=result.revision", "state.settings.roles=payload.roles", "node.textContent='저장됨 '+V.clock(new Date().toISOString())")
	if strings.Contains(success, "refresh(") {
		t.Fatal("successful save reloads the editor")
	}
	requireConsoleSequence(t, send, "result.status===409", "clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();", "finishRoleDrag(true,true)", "await get('/api/settings')", "V.settings(data,", "설정 파일이 다른 곳에서 바뀌어 다시 불러왔다", "result.status===400", "settingsError(kind", "state.saveBusy=false", "if(state.saveQueue.size && !state.saveTimer && !state.dragging)flushSettings()")
	requireConsoleText(t, js, "keepalive:path.startsWith('/settings/')", "return {...result,status:response.status}", "match(/roles\\.(\\w+)\\[(\\d+)\\]/)", ".model-error`", "node.textContent=message", "await refresh(action.startsWith('provider-')||action.startsWith('telegram-'))")
	valid := consoleTextSection(t, js, "function validRoles(", "async function flushSettings(")
	requireConsoleText(t, valid, "empty=!entry.querySelector('[name=model]').value", "card.dataset.role==='babysitter'", "card.dataset.off==='true'", "if((empty&&!off)||!markWindow(entry))valid=false")
	if strings.Contains(valid, ".length") {
		t.Fatal("explicit babysitter off must not depend on the list length")
	}
	requireConsoleText(t, edit, "if(action==='role-add'){card.dataset.off='false';entries.push({provider:'',model:'',effort:'high'})")
	choices := consoleTextSection(t, js, "function roleModelChoices(", "function markWindow(")
	requireConsoleSequence(t, choices, "unselected=select.selectedIndex<0", "select.innerHTML=V.modelOptions", "if(unselected)select.selectedIndex=-1")
}

func TestConsoleUnknownWindowMarksRequired(t *testing.T) {
	views, js, css := selectAssets(t)
	mark := consoleTextSection(t, js, "function markWindow(", "function roleChanged(")
	requireConsoleSequence(t, mark, "Number(select.selectedOptions[0]?.dataset.window||0)===0", "Number(input.value)===0", "input.classList.toggle('required',unknown)", "input.required=unknown", "entry.querySelector('.window-note').hidden=!unknown", "if(unknown){entry.querySelector('details').open=true", "entry.querySelector('.model-edit').hidden=false", "return !unknown")
	requireConsoleText(t, views, "이 모델의 컨텍스트 창을 모른다. 토큰 수를 적어야 엔진이 시작된다", `data-window="${m.context_tokens||0}"`)
	requireConsoleText(t, css, ".required{border:1px solid #c33!important}")
}

func TestConsoleRoleColumnsIndependent(t *testing.T) {
	views, _, css := selectAssets(t)
	roles := consoleTextSection(t, views, "export function roleCards(", "export function telegramState(")
	requireConsoleText(t, roles, `class="card role role-${name}" data-role="${name}"`, "[['implementer','maestro','babysitter'],['reviewer','briefer']]", `<div class="role-col">${column.map(card).join('')}</div>`)
	wide := consoleTextSection(t, css, "@container (width >= 900px)", "@container (width < 900px)")
	requireConsoleText(t, wide, "display:flex;flex-direction:row", "max-width:1136px", ".role-col{display:flex;flex-direction:column;gap:16px;flex:1 1 0;min-width:0}")
	if strings.Contains(css, "grid-template-columns:repeat(2") {
		t.Fatal("role rows still coupled")
	}
	narrow := consoleTextSection(t, css, "@container (width < 900px)", "\n.role-entry")
	requireConsoleText(t, narrow, ".role-col{display:contents}", ".role-implementer{order:1}", ".role-reviewer{order:2}", ".role-maestro{order:3}", ".role-briefer{order:4}", ".role-babysitter{order:5}")
}

func TestConsoleRoleDragReorder(t *testing.T) {
	views, js, css := selectAssets(t)
	for _, banned := range []string{"draggable=", "dragstart", "dragover", "ondrop", "aria-grabbed"} {
		if strings.Contains(views+js, banned) {
			t.Fatal("non-pointer drag:", banned)
		}
	}
	requireConsoleText(t, views, `aria-roledescription="드래그로 순서 변경"`, "actionButton('↑','role-up'", "actionButton('↓','role-down'")
	drag := consoleTextSection(t, js, "let rolePointer=", "const loginMark=")
	requireConsoleText(t, drag, "'pointerdown'", "'pointermove'", "'pointerup'", "'pointercancel'", "'pointerout'", "window.addEventListener('blur'", "event.target.closest('.model-edit,.effort-control,[name=effort]')", "event.target.closest('.model-line')", "Math.hypot(event.clientX-d.x,event.clientY-d.y)<6", "setPointerCapture(event.pointerId)")
	requireConsoleSequence(t, drag, "d.entry.cloneNode(true)", "position:'fixed',pointerEvents:'none'", "document.body.append(d.ghost)", "d.entry.classList.add('role-placeholder')", "state.dragging=d", "d.ghost.style.transform=`translate(")
	requireConsoleText(t, drag, "const list=d.card.querySelector('.role-entries')", "x<rect.left || x>rect.right || y<rect.top || y>rect.bottom", "y<r.top+r.height/2", "list.insertBefore(d.entry,next)", "translateY(${delta}px)", "requestAnimationFrame(")
	finish := consoleTextSection(t, drag, "function finishRoleDrag(", "document.addEventListener('pointerup'")
	requireConsoleSequence(t, finish, "if(cancel)for(const entry of d.order)list.append(entry)", "d.ghost.remove()", "state.dragging=null", "const changed=!cancel", "if(changed)", "d.card.dataset.edited='true'", "numberRoleEntries(d.card)", "roleChanged(d.card)", "if(state.saveQueue.size)", "flushSettings()")
	requireConsoleText(t, drag, "entry.dataset.index=String(index)", "button.dataset.index=String(index)", "disabled=index===0", "disabled=index===entries.length-1", "finishRoleDrag(true)")
	click := consoleTextSection(t, js, "document.addEventListener('click'", "document.addEventListener('keydown'")
	requireConsoleSequence(t, click, "if(state.dragged){state.dragged=false;event.preventDefault();return;}", "const toggle=", "edit.hidden=!edit.hidden")
	requireConsoleText(t, css, "touch-action:none", ".role-ghost{", ".role-placeholder{", ".role-placeholder>*{visibility:hidden}", ".role-entry{transition:transform .12s}")
}

func TestConsoleShownModelsCard(t *testing.T) {
	views, _, _ := selectAssets(t)
	settings := consoleTextSection(t, views, "export function settings(", "\n}")
	requireConsoleSequence(t, settings, "body=shownModelsCard(data.models,data.models_shown||[],data.roles)", "+roleCards(")
	card := consoleTextSection(t, views, "export function shownModelsCard(", "export function roleEntry(")
	requireConsoleText(t, card, "보일 모델", "새 모델 갱신", "['codex','claude','xai']", "models.status?.[provider]", "!status?'목록 받는 중…':!status.ok?'목록을 받지 못함 · 설정값만':!items.length?'이 provider의 모델 없음'", "esc(status?.error||'')", "configured.has(key)", "used?'역할에 설정됨':''", "used?'disabled':''", "data-shown=", "newModels.has(key)?'<span class=\"badge\">새 모델</span>'")
	options := consoleTextSection(t, views, "export function modelOptions(", "export function shownModelsCard(")
	requireConsoleText(t, options, "!shown.length || shown.includes(provider+':'+m.id) || configured.has(provider+':'+m.id)", "for(const key of [...configured,value])")
}

func TestConsoleModelsRefresh(t *testing.T) {
	_, js, _ := selectAssets(t)
	load := consoleTextSection(t, js, "async function loadSettingsModels(", "function paintPagePanel(")
	requireConsoleSequence(t, load, "const previous=new Set(", "state.modelsBusy=true", "if(force)state.models=null", "paintShownModels()", "await get('/api/settings/models')", "state.newModels=force?new Set(", ".filter(key=>!previous.has(key))", "state.models=models;state.settings.models=models", "fillModelChoices()", "finally {state.modelsBusy=false;paintShownModels();}")
	requireConsoleText(t, load, "V.shownModelsCard(", "state.newModels,state.modelsBusy", "roleModelChoices(entry);markWindow(entry)")
	requireConsoleText(t, js, "if(action==='models-refresh'){await loadSettingsModels(true);return;}")
	change := consoleTextSection(t, js, "document.addEventListener('change'", "async function post(")
	requireConsoleSequence(t, change, "matches('[data-shown]')", "state.settings.models_shown=", "fillModelChoices();autosave('models')")
	send := consoleTextSection(t, js, "async function flushSettings(", "function settingsError(")
	requireConsoleText(t, send, "shown:[...(state.settings.models_shown||[])]", "post('/settings/'+kind", "state.saveBusy=true")
}
