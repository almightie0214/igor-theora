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
	for _, banned := range []string{"save-roles", `name="provider"`, `<input name="model"`, `<select name="model">`, "datalist", "rolesDirty"} {
		if strings.Contains(views+js, banned) {
			t.Fatal("obsolete model editor:", banned)
		}
	}
	entry := consoleTextSection(t, views, "export function roleEntry(", "export function roleCards(")
	requireConsoleText(t, entry, `data-model="${esc(value)}"`, "modelMenu(name,value,models,shown,configured,index,count)", "r.provider+':'+r.model")
	menu := consoleTextSection(t, views, "export function modelMenu(", "export function shownModelsCard(")
	requireConsoleText(t, menu, "['codex','claude','xai']", `<div class="menu-head">${providerName(provider)}</div>`, `data-pick="${esc(key)}"`, "esc(m.id)", "m.listed?'':' (목록에 없음)'", "offRoles.includes(name)?option('','끄기'):''")
	requireConsoleText(t, views, "codex:'Codex',claude:'Claude',xai:'xAI'")
	selected := consoleTextSection(t, js, "function selectedModel(", "function bindRoleEntries(")
	requireConsoleText(t, selected, "entry.dataset.model||''", "value.indexOf(':')", "provider:value.slice(0,colon),model:value.slice(colon+1)")
	requireConsoleText(t, js, "entry.querySelector('.model-name small').textContent=r.provider", "fast.disabled=provider!=='codex'", "claude:['low','medium','high']", "xai:['low','high']")
}

func TestConsoleRolesAutosave(t *testing.T) {
	_, js, _ := selectAssets(t)
	bind := consoleTextSection(t, js, "function bindRoleEntries(", "function roleBadges(")
	requireConsoleText(t, bind, "if(V.offRoles.includes(card.dataset.role) && !value){offRole(card);return;}", "entry.querySelector('[name=context_tokens]').onchange=()=>roleChanged(card)", "roleChanged(button.closest('.role'))")
	effort := consoleTextSection(t, js, "function roleEffort(", "function roleModelChoices(")
	requireConsoleText(t, effort, "range.onchange=()=>roleChanged(entry.closest('.role'))")
	input := consoleTextSection(t, effort, "range.oninput=", "range.onchange=")
	if strings.Contains(input, "roleChanged") || strings.Contains(input, "autosave") {
		t.Fatal("slider input writes")
	}
	edit := consoleTextSection(t, js, "function editRole(", "function roleEffort(")
	requireConsoleText(t, edit, "role-up", "role-down", "role-delete", "if(action==='role-add')", "return;}", "roleChanged(card)")
	queue := consoleTextSection(t, js, "function autosave(", "function validRoles(")
	requireConsoleSequence(t, queue, "clearTimeout(state.saveTimer)", "state.saveQueue.add(kind)", "saveMark(kind,'pending')", "if(state.dragging)return", "state.saveTimer=setTimeout(", "flushSettings();},500)")
	send := consoleTextSection(t, js, "async function flushSettings(", "function settingsError(")
	requireConsoleSequence(t, send, "if(state.saveBusy)return state.saveRequest", "if(state.dragging || !state.saveQueue.size)return", "state.saveBusy=true", "state.saveRequest=saveSettingsQueue()")
	requireConsoleSequence(t, send, "async function sendSettings()", "state.saveQueue.delete(kind)", "if(kind==='roles'&&!validRoles())", "state.saveDrafts.get(kind)", "saveMark(kind,'saving')", "await post(path,['roles','retro','models'].includes(kind)?{revision:state.settings.revision,...payload}:payload)")
	success := consoleTextSection(t, send, "if(result.status===200)", "else if(result.status===409)")
	requireConsoleSequence(t, success, "state.settings.revision=result.revision", "state.saveDrafts.get(kind)===payload", "saveMark(kind,'saved')")
	requireConsoleText(t, queue, "state.settings.roles=payload.roles")
	if strings.Contains(success, "refresh(") {
		t.Fatal("successful save reloads the editor")
	}
	requireConsoleSequence(t, send, "result.status===409", "clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();", "finishDrag(true,true)", "await get('/api/settings')", "if(screen==='settings')paintSettings(data)", "설정 파일이 다른 곳에서 바뀌어 다시 불러왔다", "result.status===400", "settingsError(kind")
	requireConsoleText(t, js, "keepalive:path.startsWith('/settings/')", "return {...result,status:response.status}", "match(/roles\\.(\\w+)\\[(\\d+)\\]/)", ".model-error`", "node.innerHTML=V.esc(message)", "await refresh(action.startsWith('provider-')||action.startsWith('telegram-')||action.startsWith('judge-'))")
	valid := consoleTextSection(t, js, "function validRoles(", "async function flushSettings(")
	requireConsoleText(t, valid, "empty=!entry.dataset.model", "V.offRoles.includes(card.dataset.role)", "card.dataset.off==='true'", "if((empty&&!off)||!markWindow(entry))valid=false")
	if strings.Contains(valid, ".length") {
		t.Fatal("explicit optional role off must not depend on the list length")
	}
	requireConsoleText(t, edit, "if(action==='role-add'){card.dataset.off='false';entries.push({provider:'',model:'',effort:'high'})", "openMenu(card.querySelector('.role-entry:last-child .model-name'))")
	choices := consoleTextSection(t, js, "function roleModelChoices(", "function markWindow(")
	requireConsoleSequence(t, choices, "focused=menu.contains(document.activeElement)", "menu.innerHTML=V.modelMenu", "?.focus()")
}

func TestConsoleUnknownWindowMarksRequired(t *testing.T) {
	views, js, css := selectAssets(t)
	mark := consoleTextSection(t, js, "function markWindow(", "function roleChanged(")
	requireConsoleSequence(t, mark, "V.modelWindow(state.settings.models,value)>0", "tokens=Number(input.value)", "unknown=!!value && !known && tokens===0", "input.classList.toggle('required',unknown)", "input.required=unknown", "entry.querySelector('.window-note').hidden=!unknown", "return !unknown")
	requireConsoleText(t, views, "이 모델의 컨텍스트 창을 모른다. 토큰 수를 적어야 엔진이 시작된다", "modelWindow(models,value)===0")
	requireConsoleText(t, css, ".required{border:1px solid var(--danger-text)!important}")
}

func TestConsoleRoleColumnsIndependent(t *testing.T) {
	views, _, css := selectAssets(t)
	roles := consoleTextSection(t, views, "export function roleCards(", "export function telegramState(")
	requireConsoleText(t, roles, `class="settings-section role role-${name}" data-role="${name}"`, "for(const name of offRoles)(height(left)<=height(right)?left:right).push(name)", "[left,right].map(", `<div class="role-col">${column.map(card).join('')}</div>`)
	wide := consoleTextSection(t, css, "@container (width >= 900px)", "@container (width < 900px)")
	requireConsoleText(t, wide, "display:flex;flex-direction:row", "max-width:1136px", ".role-col{display:flex;flex-direction:column;gap:0;flex:1 1 0;min-width:0}")
	if strings.Contains(css, "grid-template-columns:repeat(2") {
		t.Fatal("role rows still coupled")
	}
	narrow := consoleTextSection(t, css, "@container (width < 900px)", "\n.role-entry")
	requireConsoleText(t, narrow, ".role-col{display:contents}", ".role-implementer{order:1}", ".role-reviewer{order:2}", ".role-maestro{order:3}", ".role-designer{order:4}", ".role-briefer{order:5}", ".role-curator{order:6}", ".role-retro{order:7}")
}

func TestConsoleRoleDragReorder(t *testing.T) {
	views, js, css := selectAssets(t)
	for _, banned := range []string{"draggable=", "dragstart", "dragover", "ondrop", "aria-grabbed"} {
		if strings.Contains(views+js, banned) {
			t.Fatal("non-pointer drag:", banned)
		}
	}
	requireConsoleText(t, views, `aria-roledescription="드래그로 순서 변경"`, "move('위로','up',index===0)", "move('아래로','down',index===count-1)")
	drag := consoleTextSection(t, js, "const dragKinds=[", "const loginMark=")
	requireConsoleText(t, drag, "'pointerdown'", "'pointermove'", "'pointerup'", "'pointercancel'", "'pointerout'", "window.addEventListener('blur'", "{handle:'.model-line',skip:'.model-menu,.effort-control,[name=effort]',item:'.role-entry',list:'.role-entries',drop:roleDropped}", "event.target.closest(kind.skip)", "Math.hypot(event.clientX-d.x,event.clientY-d.y)<6", "setPointerCapture(event.pointerId)")
	requireConsoleSequence(t, drag, "closeMenus();", "d.ghost=dragGhost(d.entry)", "position:'fixed',pointerEvents:'none'", "document.body.append(d.ghost)", "d.entry.classList.add('drag-placeholder')", "state.dragging=d", "d.ghost.style.transform=`translate(")
	requireConsoleText(t, drag, "const list=d.list, rect=list.getBoundingClientRect()", "x<rect.left || x>rect.right || y<rect.top || y>rect.bottom", "y<r.top+r.height/2", "list.insertBefore(d.entry,next)", "translateY(${delta}px)", "requestAnimationFrame(")
	finish := consoleTextSection(t, drag, "function finishDrag(", "// The new row order")
	requireConsoleSequence(t, finish, "if(cancel)for(const entry of d.order)list.append(entry)", "d.ghost.remove()", "state.dragging=null", "const changed=!cancel", "d.kind.drop(d,changed,discard)", "function roleDropped(d,changed,discard)", "if(changed)", "card.dataset.edited='true'", "numberRoleEntries(card)", "roleChanged(card)", "if(state.saveQueue.size)", "autosave('roles')")
	requireConsoleText(t, drag, "entry.dataset.index=String(index)", "[data-move=up]').disabled=index===0", "[data-move=down]').disabled=index===entries.length-1", "finishDrag(true)")
	click := consoleTextSection(t, js, "document.addEventListener('click'", "document.addEventListener('keydown'")
	requireConsoleSequence(t, click, "if(state.dragged){state.dragged=false;event.preventDefault();return;}", "if(menuButton){toggleMenu(menuButton);return;}")
	requireConsoleText(t, css, "touch-action:none", ".drag-ghost{", ".drag-placeholder{", ".drag-placeholder>*{visibility:hidden}", ".role-entry{transition:transform .12s}")
}

func TestConsoleShownModelsCard(t *testing.T) {
	views, _, _ := selectAssets(t)
	settings := consoleTextSection(t, views, "export function settings(", "\n}")
	requireConsoleSequence(t, settings, "body=shownModelsCard(data.models,data.models_shown||[],data.roles)", "+roleCards(")
	card := consoleTextSection(t, views, "export function shownModelsCard(", "export function roleEntry(")
	requireConsoleText(t, card, "사용 모델 · ", "새 모델 갱신", "['codex','claude','xai']", "models.status?.[provider]", "!status?'목록 받는 중…':!status.ok?'목록을 받지 못함 · 설정값만':!items.length?'이 provider의 모델 없음'", "esc(status?.error||'')", "configured.has(key)", "used?'역할에 설정됨':''", "used?'disabled':''", "data-shown=", "newModels.has(key)?'<span class=\"badge\">새 모델</span>'")
	menu := consoleTextSection(t, views, "export function modelMenu(", "export function shownModelsCard(")
	requireConsoleText(t, menu, "!shown.length || shown.includes(provider+':'+m.id) || configured.has(provider+':'+m.id)", "for(const key of [...configured,value])")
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
	requireConsoleText(t, js, "shown:[...(state.settings.models_shown||[])]")
	requireConsoleText(t, send, "'/settings/'+kind", "state.saveBusy=true")
}
