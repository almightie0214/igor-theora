package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// These checks consume the embedded script, including the guards around DOM
// writes. Browser interaction is checked separately by the operational session.
func navScript(t *testing.T) string {
	data, err := consoleFiles.ReadFile("console/console.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConsoleNavigateInPage(t *testing.T) {
	t.Parallel()
	js := navScript(t)
	click := consoleTextSection(t, js, "document.addEventListener('click',event=>", "document.addEventListener('keydown',event=>")
	requireConsoleSequence(t, click, "closest('a[href]')", "event.button===0", "!event.ctrlKey", "!event.shiftKey", "!event.metaKey", "!event.altKey", "!link.hasAttribute('target')", "url.origin===location.origin", "consolePath(url.pathname)", "event.preventDefault();navigate(url.pathname+url.search)")
	paths := consoleTextSection(t, js, "function consolePath(", "try { document.documentElement")
	requireConsoleText(t, paths, "'/'", "'/tasks'", "'/done'", "'/projects'", "'/usage'", "'/usage-view'", "'/settings'", "'/settings/accounts'", "'/settings/roles'", "'/settings/notify'", "'/settings/budget'", `^\/task\/[^/]+\/[^/]+$`)
	nav := consoleTextSection(t, js, "async function navigate(", "window.addEventListener('popstate'")
	requireConsoleSequence(t, nav, "history.pushState", "applyRoute(firstSend)", "await view(serial,true)")
	pop := consoleTextSection(t, js, "window.addEventListener('popstate'", "function consolePath(")
	requireConsoleSequence(t, pop, "applyRoute()", "await view(serial,true)")
	apply := consoleTextSection(t, js, "function applyRoute(", "async function leaveSettings(")
	requireConsoleSequence(t, apply, "route=location.pathname", "routeTask=", "home=", "screen=", "clearTaskDetail(false)", "$('title').textContent", "document.body.dataset.screen", "$('counts').hidden", "$('page-tools').hidden", "$('page-summary').hidden", "if(['projects','compare'].includes(screen))$('toolbar-right').append(tools)", "else $('search').before(tools)", "$(screen==='usage'?'toolbar-right':'toolbar-left').append(summary)", "$('filters').hidden=!['tasks','done','projects','usage','compare'].includes(screen)", "$('search').hidden", "link.classList.toggle('active'")
	for _, fragment := range []string{nav, pop, apply} {
		for _, forbidden := range []string{"/api/snapshot", "/api/quotas", "refresh(", "location.reload", "quota-card"} {
			if strings.Contains(fragment, forbidden) {
				t.Fatal("route change refreshes document or sidebar", forbidden)
			}
		}
	}
	if strings.Contains(pop+apply, "history.") || strings.Contains(js, "const routeTask") || strings.Contains(js, "openedRoute") {
		t.Fatal("fixed route or history mutation on back navigation")
	}
	requireConsoleText(t, js, "paintIcons();\napplyRoute();\nrefresh();", "board();await routeDetail()", "const key=(state.source||currentProject())+'/'+routeTask", "state.selected!==key || state.runFocus", "await openTask(key,false)", "if(changeURL)history.replaceState(null,'',home)", "if(changeURL){state.runFocus='';history.replaceState(null,'',taskAddress(key));}")
}

func TestConsoleNavigateSettingsSave(t *testing.T) {
	t.Parallel()
	js := navScript(t)
	leave := consoleTextSection(t, js, "async function leaveSettings(", "async function navigate(")
	requireConsoleSequence(t, leave, "if(state.dragging)return false", "clearTimeout(state.saveTimer);state.saveTimer=null", "while(state.saveBusy || state.saveQueue.size)", "await flushSettings()", "return !state.dragging")
	nav := consoleTextSection(t, js, "async function navigate(", "function consolePath(")
	requireConsoleSequence(t, nav, "await leaveSettings()", "history.pushState", "applyRoute(firstSend)", "await leaveSettings()", "applyRoute()")
	queue := consoleTextSection(t, js, "async function flushSettings(", "function settingsError(")
	requireConsoleSequence(t, queue, "if(state.saveBusy)return state.saveRequest", "state.saveBusy=true", "state.saveRequest=saveSettingsQueue()", "while(state.saveQueue.size && !state.saveTimer && !state.dragging)await sendSettings()", "finally{state.saveBusy=false;}", "state.saveQueue.delete(kind)", "roles:readRoles()", "await post('/settings/'+kind", "result.status===409", "await get('/api/settings')", "state.settings=data", "if(screen==='settings')paintSettings(data)")
	view := consoleTextSection(t, js, "if (!state.settings ||", "async function loadSettingsModels(")
	requireConsoleSequence(t, view, "if(state.settingsBusy || state.dragging)return", "if(state.saveBusy || state.saveQueue.size)return", "await get('/api/settings')", "state.settings=data", "if(screen==='settings')paintSettings(data)", "else if(redraw)paintSettings(state.settings)", "function paintSettings(data)", "$('content').innerHTML=V.settings(data,", "bindRoleEntries(card)", "loadSettingsModels()", "loadBudget()")
	// Submenu navigation uses the loaded settings; notify polling is not an
	// extra settings read on navigation. Entry from another screen is fresh.
	requireConsoleText(t, js, "if(screen==='settings' && previous!=='settings')state.settingsDirty=true", "!state.settingsDirty && route==='/settings/notify' && !redraw")
}

func TestConsoleNavigateDropsLateView(t *testing.T) {
	t.Parallel()
	js := navScript(t)
	nav := consoleTextSection(t, js, "async function navigate(", "window.addEventListener('popstate'")
	requireConsoleSequence(t, nav, "const serial=++state.serial", "history.pushState", "applyRoute(firstSend)", "await view(serial,true)")
	pop := consoleTextSection(t, js, "window.addEventListener('popstate'", "function consolePath(")
	requireConsoleSequence(t, pop, "if(!state.snapshot){applyRoute();return;}", "const serial=++state.serial", "applyRoute()", "await view(serial,true)")
	click := consoleTextSection(t, js, "const link=event.target.closest('a[href]')", "if(!event.target.closest('.model-pick")
	requireConsoleSequence(t, click, "link && state.snapshot", "event.preventDefault();navigate(")
	done := consoleTextSection(t, js, "if (screen==='done')", "if (screen==='usage')")
	requireConsoleSequence(t, done, "await get('/api/project-done?'+new URLSearchParams(", "if (serial!==state.serial) return", "paintDone()")
	paint := consoleTextSection(t, js, "function paintDone()", "function toggleDoneGoal(")
	requireConsoleSequence(t, paint, "html=V.doneTable(state.browse,state.doneOpen", "if(!$('prev') || html!==state.doneHTML)", "root.innerHTML=html")
	usage := consoleTextSection(t, js, "if (screen==='usage')", "if (state.settings &&")
	requireConsoleSequence(t, usage, "await get('/api/usage?by='", "if (serial!==state.serial) return", "$('page-tools').innerHTML", "$('page-summary').textContent", "$('content').innerHTML=V.usage(data")
}

func TestConsoleRefreshCoalesces(t *testing.T) {
	t.Parallel()
	js := navScript(t)
	refresh := consoleTextSection(t, js, "async function refresh(", "async function refreshRounds(")
	requireConsoleSequence(t, refresh, "if(reloadSettings){state.settingsDirty=true;state.settingsSerial++;}", "if(state.refreshRequest){state.refreshAgain=true;return state.refreshRequest;}", "state.refreshRequest=refreshRounds()", "await state.refreshRequest", "finally{state.refreshRequest=null;}")
	if strings.Contains(refresh, "get(") || strings.Contains(refresh, "fetch(") {
		t.Fatal("overlapping refresh sends its own requests")
	}
	rounds := consoleTextSection(t, js, "async function refreshRounds(", "async function refreshOnce(")
	requireConsoleSequence(t, rounds, "do {", "state.refreshAgain=false", "await refreshOnce()", "while(state.refreshAgain)")
	once := consoleTextSection(t, js, "async function refreshOnce(", "function revealDetail(")
	// Both reads finish before an error is thrown, so an early quota failure
	// cannot allow the next round to overlap a still-pending snapshot.
	requireConsoleSequence(t, once, "await Promise.all([get('/api/snapshot'),get('/api/quotas')]", "request.then(value=>({value}),error=>({error}))", "for(const read of reads)if(read.error)throw read.error", "if (serial!==state.serial) return", "state.snapshot=snapshot", "await view(serial)", "catch(error)")
	if strings.Count(js, "get('/api/snapshot')") != 1 {
		t.Fatal("snapshot can be requested outside the serialized rounds")
	}
}

func TestConsoleSettingsBudgetSplit(t *testing.T) {
	t.Parallel()
	dir, _, _, h := limitsConsole(t)
	// No budget manifest/source tree is needed to query the normal settings.
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
	var settings map[string]json.RawMessage
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &settings) != nil || settings["roles"] == nil || settings["budget"] != nil {
		t.Fatal(out.Code, out.Body)
	}
	writeTestFile(t, filepath.Join(dir, "theora.budget.json"), `{"core_lines":10,"core_package_lines":10,"cmd_theora_lines":20,"core_packages":2,"sqlite_tables":2}`)
	writeTestFile(t, filepath.Join(dir, "core", "demo", "source.go"), "package demo\nvar A = 1\n")
	writeTestFile(t, filepath.Join(dir, "cmd", "theora", "source.go"), "package main\nvar B = 2\n")
	writeTestFile(t, filepath.Join(dir, "core", "store", "schema.sql"), "CREATE TABLE tasks (id INTEGER);\n")
	for _, tc := range []struct {
		method, site string
		code         int
	}{{"GET", "", 200}, {"GET", "same-origin", 200}, {"GET", "none", 200}, {"GET", "cross-site", 403}, {"GET", "same-site", 403}, {"POST", "same-origin", 405}} {
		out := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "http://localhost:1234/api/settings/budget", nil)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		h.ServeHTTP(out, req)
		if out.Code != tc.code {
			t.Fatal(tc, out.Code, out.Body)
		}
		if tc.code == 200 {
			var budget struct {
				Limits, Measured map[string]int
				Error            string
			}
			if err := json.Unmarshal(out.Body.Bytes(), &budget); err != nil || budget.Error != "" || budget.Limits["core_lines"] != 10 || budget.Measured["core_lines"] != 2 {
				t.Fatal(budget, err, out.Body)
			}
		}
	}
	js := navScript(t)
	budget := consoleTextSection(t, js, "async function loadBudget(", "async function loadSettingsModels(")
	requireConsoleSequence(t, budget, "if(route!=='/settings/budget')return", "await get('/api/settings/budget')", "card!==document.querySelector('.budget-card')", "card.outerHTML=V.budgetCard(budget)")
}

func TestConsoleLogKeepsScroll(t *testing.T) {
	t.Parallel()
	js := navScript(t)
	load := consoleTextSection(t, js, "async function loadLog(", "function drawLogRun(")
	structured := consoleTextSection(t, load, "const runs=await get(taskReadPath('/api/log/'", "}catch(error)")
	requireConsoleSequence(t, structured, "if(serial!==state.logSerial", "const top=box.scrollTop,bottom=box.scrollHeight-top-box.clientHeight<40", "let section=$('log-run-'+run.run)", "if(!section){", "document.createElement('section')", "box.append(section);}", "drawLogRun(section,run,key)", "box.scrollTop=bottom?box.scrollHeight:top")
	if strings.Count(structured, "box.append(section)") != 1 || strings.Contains(structured, "replaceChildren") || strings.Contains(structured, "box.textContent") {
		t.Fatal("refresh rebuilds or moves existing expanded log nodes")
	}
	requireConsoleSequence(t, load, "const text=await response.text()", "const top=box.scrollTop", "box.textContent=text", "box.scrollTop=bottom?box.scrollHeight:top")
}
