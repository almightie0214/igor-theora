package main

import (
	"strings"
	"testing"
)

func TestConsoleRoleModelMenu(t *testing.T) {
	views, js, _ := selectAssets(t)
	entry := consoleTextSection(t, views, "export function roleEntry(", "export function roleCards(")
	for _, banned := range []string{"model-edit", `<select name="model">`, "role-up", "role-down"} {
		if strings.Contains(entry, banned) {
			t.Fatal("role entry keeps the old editor:", banned)
		}
	}
	if strings.Contains(views, "model-edit") || strings.Contains(views, `<select name="model">`) {
		t.Fatal("views keep the old editor")
	}
	requireConsoleSequence(t, entry, `class="model-line"`, `class="model-name"`, `<div class="model-menu" role="listbox"`, "modelMenu(name,value,models,shown,configured,index,count)")
	menu := consoleTextSection(t, views, "export function modelMenu(", "export function shownModelsCard(")
	requireConsoleText(t, menu, `role="option" data-pick="${esc(key)}"`, `aria-selected="${value===key}"`, "value===key?icons.check:''", "['codex','claude','xai']", `<div class="menu-head">${providerName(provider)}</div>`, "m.listed?'':' (목록에 없음)'", "!shown.length || shown.includes(provider+':'+m.id) || configured.has(provider+':'+m.id)")
	requireConsoleSequence(t, menu, "offRoles.includes(name)?option('','끄기'):''", "+groups+", `class="menu-actions"`, "move('위로','up',index===0)", "move('아래로','down',index===count-1)", "count>1?", `class="menu-sep" role="separator"`, `class="menu-danger" data-move="delete">삭제</button>`)
	click := consoleTextSection(t, js, "document.addEventListener('click'", "document.addEventListener('keydown'")
	requireConsoleSequence(t, click, "if(state.dragged)", "if(!event.target.closest('.model-pick,.shown-pick'))closeMenus()", "closest('[data-pick]');if(pick){pickModel(pick);return;}", "editRole('role-'+move.dataset.move,move)", "closest('.model-name,.shown-toggle');if(menuButton){toggleMenu(menuButton);return;}")
	closeAll := consoleTextSection(t, js, "function closeMenus(", "function openMenu(")
	requireConsoleText(t, closeAll, "querySelectorAll('.model-menu,.shown-menu')", "menu!==except", "menu.hidden=true", "setAttribute('aria-expanded','false')")
	open := consoleTextSection(t, js, "function openMenu(", "function toggleMenu(")
	requireConsoleSequence(t, open, "closeMenus(menu)", "menu.hidden=false", "button.setAttribute('aria-expanded','true')", "[aria-selected=true]", ".focus()")
	keys := consoleTextSection(t, js, "function menuKey(", "function offRole(")
	requireConsoleSequence(t, keys, "event.key==='Escape' && open", "closeMenus();open.previousElementSibling.focus()", "event.key==='ArrowDown' || event.key==='ArrowUp'", "moveMenuFocus(menu,event.key==='ArrowDown'?1:-1)", "event.key==='Enter' && event.target.matches('[data-pick]')", "pickModel(event.target)")
	requireConsoleText(t, js, "document.addEventListener('keydown',event=>{", " menuKey(event);")
	pick := consoleTextSection(t, js, "function pickModel(", "function toggleFast(")
	requireConsoleSequence(t, pick, "closeMenus()", "if(V.offRoles.includes(card.dataset.role) && !value){offRole(card);return;}", "entry.dataset.model=value", "roleChanged(card)")
	changed := consoleTextSection(t, js, "function roleChanged(", "function syncRoleCards(")
	requireConsoleText(t, changed, "autosave('roles')")
	choices := consoleTextSection(t, js, "function roleModelChoices(", "function markWindow(")
	requireConsoleText(t, choices, "menu.innerHTML=V.modelMenu(", "Number(entry.dataset.index)")
}

func TestConsoleFastToggle(t *testing.T) {
	views, js, css := selectAssets(t)
	for _, banned := range []string{"fast-mark", `name="fast"`, "name=fast", "input('fast')"} {
		if strings.Contains(views+js, banned) {
			t.Fatal("old fast control:", banned)
		}
	}
	entry := consoleTextSection(t, views, "export function roleEntry(", "export function roleCards(")
	requireConsoleSequence(t, entry, `class="icon-btn fast-toggle" aria-pressed="${codex&&r.service_tier==='priority'}"`, `aria-label="빠른 모드"`, "title=\"${codex?'fast mode':'fast는 Codex만'}\"", "${codex?'':'disabled'}>${icons.zap}</button>", `class="model-name"`)
	requireConsoleText(t, entry, "codex=r.provider==='codex'")
	toggle := consoleTextSection(t, js, "function toggleFast(", "function closeMenus(")
	requireConsoleSequence(t, toggle, "button.disabled", "button.setAttribute('aria-pressed',String(button.getAttribute('aria-pressed')!=='true'))", "roleChanged(button.closest('.role'))")
	requireConsoleText(t, js, "closest('.fast-toggle');if(fast){toggleFast(fast);return;}", "service_tier:entry.querySelector('.fast-toggle').getAttribute('aria-pressed')==='true'?'priority':'default'")
	effort := consoleTextSection(t, js, "function roleEffort(", "function roleModelChoices(")
	requireConsoleSequence(t, effort, "fast.disabled=provider!=='codex'", "if(fast.disabled)fast.setAttribute('aria-pressed','false')", "fast.disabled?'fast는 Codex만':'fast mode'")
	requireConsoleText(t, css, ".fast-toggle[aria-pressed=true]{opacity:1;color:var(--accent)}")
}

func TestConsoleWindowFieldInline(t *testing.T) {
	views, js, _ := selectAssets(t)
	entry := consoleTextSection(t, views, "export function roleEntry(", "export function roleCards(")
	requireConsoleText(t, entry, "const field=!!value && (modelWindow(models,value)===0 || tokens>0)")
	requireConsoleSequence(t, entry, `class="model-line"`, `<div class="entry-state">`, `<label class="window-field" ${field?'':'hidden'}>컨텍스트 창 (토큰)<input name="context_tokens" type="number" min="0"`, "이 모델의 컨텍스트 창을 모른다. 토큰 수를 적어야 엔진이 시작된다")
	if strings.Contains(entry, "고급") || strings.Contains(entry, "<details>") {
		t.Fatal("window field still behind the advanced section")
	}
	window := consoleTextSection(t, views, "export function modelWindow(", "export function modelMenu(")
	requireConsoleText(t, window, "(models[provider]||[]).find(m=>m.id===id)?.context_tokens||0")
	mark := consoleTextSection(t, js, "function markWindow(", "function roleChanged(")
	requireConsoleSequence(t, mark, "known=V.modelWindow(state.settings.models,value)>0", "tokens=Number(input.value)", "unknown=!!value && !known && tokens===0", "hidden=!value || (known && tokens===0 && document.activeElement!==input)", "input.classList.toggle('required',unknown)", "input.required=unknown", "return !unknown")
	bind := consoleTextSection(t, js, "function bindRoleEntries(", "function pickModel(")
	requireConsoleText(t, bind, "entry.querySelector('[name=context_tokens]').onchange=()=>roleChanged(card)")
	valid := consoleTextSection(t, js, "function validRoles(", "async function flushSettings(")
	requireConsoleText(t, valid, "if((empty&&!off)||!markWindow(entry))valid=false")
	pick := consoleTextSection(t, js, "function pickModel(", "function toggleFast(")
	requireConsoleSequence(t, pick, "[name=context_tokens]').value=0", ".window-field').hidden=true", "roleChanged(card)")
}

func TestConsoleRoleCardText(t *testing.T) {
	views, js, css := selectAssets(t)
	for _, banned := range []string{"변경은 다음 theora run 시작부터 적용", "보일 모델"} {
		if strings.Contains(views+js, banned) {
			t.Fatal("obsolete text:", banned)
		}
	}
	requireConsoleText(t, views, "사용 모델", `actionButton('모델 추가','role-add')`, "action==='role-add'?'plus'")
	add := consoleTextSection(t, css, ".settings-section h2{", "}")
	requireConsoleText(t, add, "font-size:15px", "font-weight:600")
}

func TestConsoleShownModelsMenu(t *testing.T) {
	views, js, _ := selectAssets(t)
	card := consoleTextSection(t, views, "export function shownModelsCard(", "export function roleEntry(")
	requireConsoleText(t, card, "!status?'목록 받는 중…':!status.ok?'목록을 받지 못함 · 설정값만':!items.length?'이 provider의 모델 없음'", `type="checkbox" data-shown="${esc(key)}"`, "used?'disabled':''", "used?'역할에 설정됨':''", "newModels.has(key)?'<span class=\"badge\">새 모델</span>'")
	requireConsoleSequence(t, card, "새 모델 갱신", `class="shown-toggle"`, "사용 모델 · ${shown.length?shown.length+'개':'전부'} ${icons.down}", `<div class="shown-menu"`, "${groups}", "</div></div>")
	paint := consoleTextSection(t, js, "function paintShownModels(", "function fillModelChoices(")
	requireConsoleSequence(t, paint, "const open=!card.querySelector('.shown-menu').hidden, focus=document.activeElement", "focus.dataset.shown?`[data-shown=\"${CSS.escape(focus.dataset.shown)}\"]`", "focus.dataset.action?`[data-action=", "card.outerHTML=V.shownModelsCard(", "if(open)openMenu(next.querySelector('.shown-toggle'),false)", "next.querySelector(selector)", "target.focus()")
	change := consoleTextSection(t, js, "document.addEventListener('change'", "async function post(")
	requireConsoleText(t, change, "fillModelChoices();autosave('models')")
}
