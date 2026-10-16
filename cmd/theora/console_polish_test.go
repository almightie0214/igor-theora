package main

import (
	"regexp"
	"strings"
	"testing"
)

func polishAssets(t *testing.T) map[string]string {
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	assets := map[string]string{"html": servedConsoleText(t, h, "/tasks")}
	for _, name := range []string{"console.js", "views.js", "console.css"} {
		assets[name] = servedConsoleText(t, h, "/static/"+name)
	}
	return assets
}

func TestConsoleClockFormat(t *testing.T) {
	t.Parallel()
	a := polishAssets(t)
	for name, text := range a {
		for _, excluded := range []string{"toLocaleTimeString", "toLocaleDateString", "new Date(value).toLocaleString", "Intl."} {
			if strings.Contains(text, excluded) {
				t.Fatalf("%s has locale-dependent time: %s", name, excluded)
			}
		}
	}
	formats := consoleTextSection(t, a["views.js"], "const pad", "export const taskKey")
	requireConsoleText(t, formats, "padStart(2,'0')", "getHours()", "getMinutes()", "getSeconds()", "getFullYear()", "getMonth()+1", "getDate()", "padStart(4,'0')", "startsWith('0001')", "Number.isFinite(date.getTime())", "export function clock(at)", "export function stamp(at)", "hourMinute(date)", "'—'")
	requireConsoleText(t, a["console.js"], `<time title="${V.esc(V.stamp(e.at))}">${e.more?'<span class="event-arrow">▸</span>':''}${V.clock(e.at)}</time>`)
	timeRule := consoleTextSection(t, a["console.css"], ".event time{", "}")
	requireConsoleText(t, timeRule, "white-space:nowrap", "monospace", "tabular-nums")
	requireConsoleText(t, a["views.js"], "totals[key].toLocaleString()")
	requireConsoleText(t, a["console.js"], "node.textContent='저장됨 '+V.clock(new Date().toISOString())")
}

func TestConsoleNarrowTables(t *testing.T) {
	t.Parallel()
	a := polishAssets(t)
	requireConsoleText(t, a["console.css"], ".table-scroll{width:100%;max-width:100%;min-width:0;overflow-x:auto", "touch-action:pan-x pan-y")
	requireConsoleText(t, a["console.js"], "return V.columnCount('board')", "cell.colSpan=boardColumns()", "V.groupRow(status,tasks.length,collapsed,boardColumns())")
	row := consoleTextSection(t, a["views.js"], "export function taskRow", "export function detailFacts")
	requireConsoleText(t, row, `data-col="goal"`, `data-col="attempt"`, `data-col="touches"`, `data-col="updated"`)
	done := consoleTextSection(t, a["views.js"], "export function doneTable", "export function usageSummary")
	requireConsoleText(t, done, "tableFrame('done','',rows)", `data-col="attempt"`, `data-col="commit"`, `data-col="completed"`)
	for _, old := range []string{"narrow-hide", "col-extra", "detail-only", ".task-table th:nth-child", ".task-table th:first-child"} {
		if strings.Contains(a["console.css"]+row+done, old) {
			t.Fatal("viewport-dependent column removal or positional width remains", old)
		}
	}
}

func TestConsoleSmallFixes(t *testing.T) {
	t.Parallel()
	a := polishAssets(t)
	done := consoleTextSection(t, a["views.js"], "export function doneTable", "export function usageSummary")
	requireConsoleText(t, done, `<td data-col="id" class="mono muted">${clipped(taskLabel(t,false))}`)
	if strings.Contains(done, "taskLink(") {
		t.Fatal("done ID must not be a button")
	}
	requireConsoleText(t, a["console.css"], ".provider-table{table-layout:fixed}", ".provider-table th:first-child{width:20%}", ".provider-table th:last-child{width:110px}", "#quota-card{margin-top:auto;")
	requireConsoleSequence(t, a["html"], `id="content-wrap"`, `id="filters"`, `id="project-filter"`, `id="page-tools"`, `id="search"`, `id="content"`)
	for _, name := range []string{"html", "console.js", "views.js"} {
		for _, removed := range []string{"goalFilter", "goal-filter"} {
			if strings.Contains(a[name], removed) {
				t.Fatalf("%s still contains %s", name, removed)
			}
		}
	}
	for _, old := range []string{"#user", ".user-badge", "order:-1"} {
		if strings.Contains(a["console.css"], old) {
			t.Fatal("obsolete sidebar style", old)
		}
	}
	// Run-control §6 explicitly restores these controls in the settings footer.
	requireConsoleSequence(t, a["views.js"], `class="card settings-exit"`, "엔진 프로세스를 끕니다. 진행 중 run은 끊기고 다음 시작 때 이어 갑니다.", "actionButton('엔진 끄기','engine-stop')", "actionButton('UI 종료','ui-stop')")
	for name, text := range a {
		if name == "views.js" {
			text = strings.Replace(text, "actionButton('UI 종료','ui-stop')", "", 1)
		}
		if strings.Contains(text, "UI 종료") || strings.Contains(text, "<hr>") {
			t.Fatal("obsolete settings control outside run-control footer in", name)
		}
	}
}

func TestQuotaListControls(t *testing.T) {
	t.Parallel()
	a := polishAssets(t)
	js := a["console.js"]
	quotas := consoleTextSection(t, js, "function quotas()", "function board()")
	requireConsoleText(t, quotas, `class="quota-list-head"`, "사용현황", "조회 중…", "엔진 정지", "V.quotaDetails(row,q.key)", "addEventListener('toggle'", "if(open===state.quotaOpen)return;", "if(open)refreshQuota()")
	if strings.Contains(quotas, `data-action="quota"`) {
		t.Fatal("panel refresh button remains")
	}
	requireConsoleSequence(t, quotas, "if (html===state.quotaHTML) return;", "const scrollTop=$('quota-list').scrollTop||0", "$('quota-list').innerHTML=html;state.quotaHTML=html;", "$('quota-list').scrollTop=scrollTop")
	views := a["views.js"]
	choice := consoleTextSection(t, views, "export function quotaChoice", "export const providerName")
	requireConsoleText(t, choice, "rows.find(q=>q.key===choice)", "rows.filter(q=>q.provider===choice)", "exact || accounts.find(q=>q.connected && q.state==='active') || accounts[0] || rows[0]", `data-quota="${esc(q.key)}" tabindex="0" role="button"`, "q.key===selected?'selected'", `href="/settings/accounts"`)
	requireConsoleText(t, js, "quota&&!event.target.closest('a')", "state.quota=quota.dataset.quota", "remember('quota',state.quota)", "['Enter',' '].includes(event.key)", "tr[data-project],[data-quota]", "event.preventDefault();event.target.click()")
	requireConsoleText(t, a["console.css"], ".icon-btn{width:30px;height:30px", "justify-content:space-between", ".quota-account.selected{background:var(--select)}", ".quota-account:focus-visible{outline:2px solid var(--accent)")
	if strings.Contains(views+js, " 선택</button>") {
		t.Fatal("provider select buttons remain")
	}
}

func TestQuotaResetText(t *testing.T) {
	t.Parallel()
	a := polishAssets(t)
	views := a["views.js"]
	reset := consoleTextSection(t, views, "export function resetText", "export const taskKey")
	requireConsoleText(t, reset, "if (!date) return '—'", "seconds<=0", "리셋 지남 · ${absolute}", "seconds/86400", "seconds%86400/3600", "seconds%3600/60", "1분 이내", "${days}일", "${hours}시간", "${minutes}분", "`${left} 후 · ${absolute}`", "getMonth()+1", "getDate()", "hourMinute(date)")
	requireConsoleText(t, consoleTextSection(t, views, "export function quotaCells", "const projectProgress"), "resetText(w.resets_at)")
	requireConsoleText(t, consoleTextSection(t, views, "export function quotaWindows", "export function accountBadge"), "quotaReset(w.resets_at,now)")
	details := consoleTextSection(t, views, "export function quotaDetails", "export const providerName")
	requireConsoleText(t, details, "quotaWindows(q)")
	if strings.Contains(details, "w.resets_at") || strings.Contains(views, "리셋 ${relative(") {
		t.Fatal("duplicate or relative-only reset text")
	}
}

func TestDetailPanelLayout(t *testing.T) {
	t.Parallel()
	a := polishAssets(t)
	css := a["console.css"]
	detail := consoleTextSection(t, css, "#detail{", "}")
	requireConsoleText(t, detail, "display:flex", "flex-direction:column", "overflow:hidden", "min-height:0")
	for _, selector := range []string{"#detail-log{", "#detail-overview{"} {
		requireConsoleText(t, consoleTextSection(t, css, selector, "}"), "flex:1", "min-height:0", "overflow:auto")
	}
	for _, rule := range regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1) {
		for _, selector := range strings.Split(rule[1], ",") {
			switch strings.TrimSpace(selector) {
			case "#detail", "#detail-log", "#detail-overview", "#detail.expanded":
				if strings.Contains(rule[2], "calc(100vh") {
					t.Fatal("tab layout still depends on viewport subtraction", rule[0])
				}
			}
		}
	}
	html := a["html"]
	nav := consoleTextSection(t, html, `<div id="detail-heading"></div>`, "</nav>")
	requireConsoleText(t, nav, "<nav>", `data-detail-tab="log"`, `data-detail-tab="goal"`, `data-detail-tab="task"`, `id="raw"`)
	js := a["console.js"]
	requireConsoleText(t, js, "$('raw').hidden=state.detailTab!=='log'", `<details id="task-compose"><summary>답변 · 지시</summary><div class="compose-row"><textarea id="task-message" rows="2"`, `data-action="answer" class="btn-accent"`, `data-action="tell" hidden>지시`, "localStorage.getItem('compose')", "remember('compose',String(compose.open))", "compose.open=task.status==='blocked'", "startsWith('needs_input:')||composeOpen")
	requireConsoleText(t, css, ".compose-row{display:flex", "#task-message{flex:1", "resize:vertical")
	updates := consoleTextSection(t, js, "function taskFacts", "async function loadLog")
	requireConsoleText(t, updates, "compose.hidden=!answer&&!tell&&!$('task-message').value", "tell=task.status==='running'", "startsWith('needs_input:')")
	for _, excluded := range []string{"compose.open=", "task-message').value=", "detail-heading').innerHTML", "replaceChildren"} {
		if strings.Contains(updates, excluded) {
			t.Fatal("SSE replaces compose state", excluded)
		}
	}
	if strings.Contains(html+js+css, "log-tools") {
		t.Fatal("separate raw toolbar remains")
	}
}

func TestUIRestartKeepsNoticeAndReloads(t *testing.T) {
	t.Parallel()
	js := polishAssets(t)["console.js"]
	requireConsoleText(t, js, "function fail(error,key='') { toast(error.message,'error',key); }", "if(state.uiRevision===undefined)state.uiRevision=revision", "if(revision!==state.uiRevision)", "state.reloading=true;location.reload()", "events.addEventListener('ui',()=>toast('UI 재시작 중','info','ui',null,true))")
}
