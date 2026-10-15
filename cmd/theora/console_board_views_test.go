package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestConsoleGoalStopViews(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	js := mustConsoleAsset(t, "console.js")
	group := consoleTextSection(t, views, "export function goalGroup(", "export function finishedGoals(")
	requireConsoleText(t, group, "g.stopped", "종료됨", "goal-${start?'start':'stop'}", "data-goal=", "['done','closed'].includes(g.status)", "진행 중인 attempt는 끝까지 갑니다.")
	requireConsoleSequence(t, group, "<button data-goal-group=", "</button>${action}")
	hint := consoleTextSection(t, views, "function taskHint(", "export function detailFacts(")
	requireConsoleText(t, hint, "t.goal_stopped && ['pending','ready'].includes(t.status)", "Goal 종료됨 · Goal을 시작하면 진행")
	lane := consoleTextSection(t, views, "const heading=", "export function eventChip(")
	requireConsoleText(t, lane, "g.stopped", "종료됨")
	send := consoleTextSection(t, js, "async function sendAction(", "document.addEventListener('click'")
	requireConsoleText(t, send, "post('/run/goal',{goal:button.dataset.goal,action:action.slice(5)})")
	click := consoleTextSection(t, js, "const goalGroup=", "document.addEventListener('keydown'")
	requireConsoleText(t, click, "if(!action.disabled)writeAction(action)")
	write := consoleTextSection(t, js, "async function writeAction(", "async function sendAction(")
	requireConsoleText(t, write, "button.disabled=true", "state.goalPending={goal:button.dataset.goal,action}")
	requireConsoleSequence(t, write, "await refresh(", "catch(error)", "finally{state.writeBusy=false;button.disabled=engineAction && !!state.enginePending;", "if(goalAction){state.goalPending=null;")
}

// Follow request state through both board replacement paths and final cleanup.
// These are embedded-source checks, not browser DOM execution tests.
func TestConsoleGoalStopPending(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	views := mustConsoleAsset(t, "views.js")
	requireConsoleText(t, js, "goalPending:null")
	write := consoleTextSection(t, js, "async function writeAction(", "async function sendAction(")
	requireConsoleSequence(t, write, "if(state.writeBusy)return", "state.writeBusy=true", "state.goalPending={goal:button.dataset.goal,action}", "if(screen==='tasks' && state.boardView==='goals')goalBoard()", "await sendAction(action,button)", "await refresh(", "catch(error)", "finally{state.writeBusy=false;button.disabled=engineAction && !!state.enginePending;", "state.goalPending=null", "if(screen==='tasks' && state.boardView==='goals')goalBoard()")
	group := consoleTextSection(t, views, "export function goalGroup(", "export function finishedGoals(")
	requireConsoleText(t, group, "goalPending=null", "goalPending?.goal===g.id?goalPending.action:''", "pending?pending==='goal-start':g.stopped", "pending?(start?'시작 중…':'종료 중…'):(start?'시작':'종료')", "${pending?'disabled aria-busy=\"true\"':''}", "${label}")
	board := consoleTextSection(t, js, "function goalBoard()", "function toggleGoalGroup(")
	requireConsoleSequence(t, board, "V.goalGroup(g,folded,d.goals,state.goalPending)", "if(folded)continue", "if(html!==state.goalBoardHTML)", "body.innerHTML=html;state.goalBoardHTML=html")
	toggle := consoleTextSection(t, js, "function toggleGoalGroup(", "function graphBoard()")
	requireConsoleSequence(t, toggle, "state.goalFolds.set(id,!folded)", "goalBoard()")
	refresh := consoleTextSection(t, js, "async function refreshOnce()", "function revealDetail()")
	requireConsoleSequence(t, refresh, "state.snapshot=snapshot", "await view(serial)")
	view := consoleTextSection(t, js, "async function view(", "function paintSettings(")
	requireConsoleText(t, view, "if (screen==='tasks') {board();")
	route := consoleTextSection(t, js, "function board()", "function boardTools()")
	requireConsoleText(t, route, "if(state.boardView==='goals')return goalBoard()")
}

// Static checks consume the embedded assets. The operational session checks
// browser layout and interactions separately; no browser runtime is required.
func TestConsoleBoardViews(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	tools := consoleTextSection(t, js, "function boardTools()", "function goalFold(")
	requireConsoleText(t, tools, `aria-label="보드 보기"`, `data-board-view="status">상태별`, `data-board-view="goals">Goal별`, `data-board-view="graph">그래프`, "button.classList.toggle('active',active)", "aria-pressed")
	requireConsoleText(t, js, "boardView:'status'", "localStorage.getItem('boardView')", "if(['status','goals','graph'].includes(saved))state.boardView=saved", "catch{}")
	board := consoleTextSection(t, js, "function board()", "function boardTools()")
	requireConsoleSequence(t, board, "boardTools()", "if(state.boardView==='goals')return goalBoard()", "if(state.boardView==='graph')return graphBoard()", "V.boardTable()")
	apply := consoleTextSection(t, js, "function applyRoute(", "async function leaveSettings()")
	requireConsoleText(t, apply, "$('page-tools').hidden=!['tasks','projects','usage'].includes(screen)", "$('search').hidden=!['tasks','done'].includes(screen);")
	click := consoleTextSection(t, js, "const boardView=", "const group=")
	requireConsoleSequence(t, click, "state.boardView=boardView.dataset.boardView", "remember('boardView',state.boardView)", "navigate(listPath())")
}

func TestConsoleGoalBoard(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	views := mustConsoleAsset(t, "views.js")
	css := mustConsoleAsset(t, "console.css")
	table := consoleTextSection(t, views, "export function goalBoardTable()", "export function boardGraph(")
	requireConsoleText(t, table, `id="goal-board" class="goal-board"`, "<thead>", "<th>ID</th>", ">제목</th><th>상태</th>", "data-goal-group=", "aria-expanded", "goalLabel(g,true)", "${g.done}/${g.total}", `data-goal-group="@finished"`, "끝난 Goal", "taskLabel(t,false)", "taskHint(t,tasks,control,engine)", `tabindex="0" role="button"`)
	if strings.Contains(table, "task-table") {
		t.Fatal("three-column Goal table inherits seven-column widths")
	}
	fold := consoleTextSection(t, js, "function goalFold(", "function boardFocus(")
	requireConsoleText(t, fold, "state.goalFolds.get(V.goalKey(g)) ?? ['done','closed'].includes(g.status)")
	requireConsoleText(t, fold, "item.done || item.snapshot===state.snapshot", "state.goalBusy.has(id)", "state.goalBusy.add(id)", "state.goalBusy.delete(id)")
	requireConsoleSequence(t, fold, "const snapshot=state.snapshot", "await get(sourcePath('/api/goal/'+encodeURIComponent(goal),project))", "if(serial!==state.serial)return", "done:data.status==='done',snapshot,rows:data.tasks.map", "catch(error)", "fail(error)", "error:true", "finally")
	board := consoleTextSection(t, js, "function goalBoard()", "function toggleGoalGroup(")
	requireConsoleText(t, board, "state.goalBoardHTML=''", "d.graph_tasks||[]", "['done','closed'].includes(g.status)", "state.goalFolds.get('@finished')===false", "...(expanded?finished:[])", "if(selected && V.goalKey(g)!==selected)continue", "if(q && !rows.length)continue", "sort((a,b)=>a.seq-b.seq)", "V.goalGroup(g,folded,d.goals,state.goalPending)", "V.finishedGoals(finished.length,!expanded)", "불러오는 중…", "불러오지 못함 — 다시 펼치세요")
	requireConsoleSequence(t, board, "const folded=goalFold(g)", "const id=V.goalKey(g), current=state.browse?{rows:d.goal_tasks.filter(t=>V.goalKey(t)===id)}:ended?goalRows(id):null", "if(ended && !folded && !current)readGoalTasks(id)", "const item=ended?(current||state.goalTasks.get(id)):null")
	requireConsoleSequence(t, board, "if(html!==state.goalBoardHTML)", "boardFocus(body,'[data-task],[data-goal-group]')", "body.innerHTML=html;state.goalBoardHTML=html", "focusBoard(body,focus,'[data-task],[data-goal-group]')", "markSelected()")
	if strings.Contains(board+fold, "total") || strings.Contains(board, "innerHTML!==") {
		t.Fatal("Goal cache or rendering compares counts or live DOM")
	}
	toggle := consoleTextSection(t, js, "function toggleGoalGroup(", "function graphBoard()")
	requireConsoleSequence(t, toggle, "state.goalFolds.set(id,!folded)", "if(!folded && !state.goalTasks.get(id)?.done)state.goalTasks.delete(id)", "goalBoard()")
	focus := consoleTextSection(t, js, "function boardFocus(", "function goalBoard()")
	requireConsoleText(t, focus, "root.contains(focused)", "focused.matches(selectors)", "focused.dataset.task", "focused.dataset.goalGroup", "el.dataset.task===focus.task", "el.dataset.goalGroup===focus.group", "target?.focus({preventScroll:true})")
	rule := consoleTextSection(t, css, ".goal-board{", "@media (width < 640px){.goal-board")
	requireConsoleText(t, rule, "table-layout:fixed", "max-width:100%", "height:32px", "width:64px", "width:210px", "min-width:120px", "overflow:hidden;white-space:nowrap")
	narrow := consoleTextSection(t, css, "@media (width < 640px){.goal-board", ".board-graph")
	requireConsoleText(t, narrow, "width:54px", "width:clamp(0px,calc(100vw - 254px),108px)")
}

// Check the full refresh path, not just the cache validity predicate: stale
// rows must remain the render input during the awaited read, including search.
// This is a source-contract check, not a browser DOM execution test.
func TestConsoleClosedGoalRefreshKeepsRows(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	refresh := consoleTextSection(t, js, "async function refreshOnce()", "function revealDetail()")
	requireConsoleSequence(t, refresh, "state.snapshot=snapshot", "await view(serial)")
	view := consoleTextSection(t, js, "async function view(", "function paintSettings(")
	requireConsoleText(t, view, "if (screen==='tasks') {board();")
	board := consoleTextSection(t, js, "function board()", "function boardTools()")
	requireConsoleText(t, board, "if(state.boardView==='goals')return goalBoard()")
	rows := consoleTextSection(t, js, "function goalRows(", "async function readGoalTasks(")
	requireConsoleText(t, rows, "return item && (item.done || item.snapshot===state.snapshot)?item:null;")
	read := consoleTextSection(t, js, "async function readGoalTasks(", "function boardFocus(")
	// No cache deletion or loading entry is published before the request yields.
	requireConsoleText(t, read, "state.goalBusy.add(id);\n try {\n  const [project,goal]=id.split('/');\n  const data=await get(sourcePath('/api/goal/'+encodeURIComponent(goal),project));")
	requireConsoleSequence(t, read, "await get(", "state.goalTasks.set(id,{done:data.status==='done',snapshot,rows:data.tasks.map(t=>({...t,goal,project,readonly:!localSource(project)}))})", "finally{", "state.goalBusy.delete(id)", "if(screen==='tasks' && state.boardView==='goals')goalBoard()")
	goals := consoleTextSection(t, js, "function goalBoard()", "function toggleGoalGroup(")
	// Freshness controls the read only. The displayed item is chosen separately,
	// before search or loading logic can remove the existing Goal/task elements.
	requireConsoleText(t, goals, "const id=V.goalKey(g), current=state.browse?{rows:d.goal_tasks.filter(t=>V.goalKey(t)===id)}:ended?goalRows(id):null;\n  if(ended && !folded && !current)readGoalTasks(id);\n  // Keep the displayed rows while a closed Goal is being checked again.\n  const item=ended?(current||state.goalTasks.get(id)):null;")
	requireConsoleSequence(t, goals, "const item=ended?(current||state.goalTasks.get(id)):null", "const rows=(state.browse?current.rows:ended?item?.rows||[]:all.filter(t=>t.goal===g.id && t.project===g.project)).filter(matches)", "if(q && !rows.length)continue", "V.goalGroup(g,folded,d.goals,state.goalPending)", "if(ended && (!item || item.error))", "else html+=rows.map(t=>V.goalTaskRow(t,all,state.snapshot.control,state.snapshot.engine.state)).join('')", "if(html!==state.goalBoardHTML)", "boardFocus(body,", "body.innerHTML=html;state.goalBoardHTML=html", "focusBoard(body,focus,")
}

// The API fixture demonstrates why closed Goal cache validity cannot use
// status or row count: a single retried Task can finish with both unchanged.
func TestConsoleClosedGoalTasksChange(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"s","tasks":[{"id":"a","title":"First","spec":"s","touches":["a.txt"]},{"id":"b","title":"Second","spec":"s","touches":["b.txt"]}]}`)
	ctx := context.Background()
	if _, err := s.CloseGoal(ctx, "g", "stop", "human"); err != nil {
		t.Fatal(err)
	}
	var before, after struct {
		Status string
		Tasks  []struct{ ID, Status string }
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &before); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "0123456789abcdef"})
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &after); err != nil {
		t.Fatal(err)
	}
	if before.Status != "closed" || after.Status != "closed" || len(before.Tasks) != 3 || len(after.Tasks) != 3 {
		t.Fatalf("Goal status/count changed: before=%+v after=%+v", before, after)
	}
	if before.Tasks[0].ID != "a" || before.Tasks[0].Status != "blocked" || after.Tasks[0].ID != "a" || after.Tasks[0].Status != "done" || after.Tasks[1].Status != "blocked" {
		t.Fatalf("single retried Task: before=%+v after=%+v", before, after)
	}
}

func TestConsoleBoardGraph(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	js := mustConsoleAsset(t, "console.js")
	css := mustConsoleAsset(t, "console.css")
	graph := consoleTextSection(t, views, "export function boardGraph(", "export function eventChip(")
	requireConsoleText(t, graph, "열린 Goal이 없습니다.", "<svg", "<foreignObject", `class="graph-node${p.outside?' outside':''}`, "data-task=", "data-status=", `tabindex="0" role="button"`, "taskLabel(t)", "graphLayout(nodes,[g],true)", "graphRoutes(positions)", "goalLabel(g,true)", "data-graph-goal=", "data-graph-scroll=", "graph-edge wait", "파일 겹침", "marker-end", "${edges}${cards}")
	for _, forbidden := range []string{"style=", "http", "<script"} {
		if strings.Contains(graph, forbidden) {
			t.Fatal("graph violates offline CSP", forbidden)
		}
	}
	group := consoleTextSection(t, views, "export function goalGroup(", "export function finishedGoals(")
	requireConsoleText(t, group, "waits_for", "선행 G-", "파일 대기 G-", "goalWaitChips(g.waits_for,goals.filter(peer=>peer.project===g.project)")
	lane := consoleTextSection(t, graph, "const heading=", "</section>`;")
	requireConsoleText(t, lane, "goalWaitChips(g.waits_for,goals)")
	chips := consoleTextSection(t, views, "function goalWaitChips(", "export function goalGroup(")
	requireConsoleText(t, chips, "goals.find(g=>g.id===w.goal)", "goalLabel(g,true)", "`G-${w.seq}`", "title=", "esc(")
	refs := consoleTextSection(t, views, "function refLabel(", "function taskHint(")
	requireConsoleText(t, refs, "`G-${dep.goal_seq} T-${dep.seq}`", "taskLabel(dep,false)")
	hint := consoleTextSection(t, views, "function taskHint(", "export function detailFacts(")
	requireConsoleText(t, hint, "파일 대기: ", "refLabel(", "t.status==='ready' && t.waits?.length", "refs(t.deps||[])", "refs(t.waits)", "||id")
	nodes := consoleTextSection(t, views, "export function graphNodes(", "export function boardGraph(")
	requireConsoleText(t, nodes, ".links", ".waits", "if(!goal && !q)return all", "return all.filter(", "refs.has(taskKey(t))")
	waitEdges := consoleTextSection(t, graph, "if(e.wait)", "const edgeClass=")
	requireConsoleText(t, waitEdges, "${e.d}", "graph-edge wait", "<title>파일 겹침</title>", "continue;")
	if strings.Contains(waitEdges, "marker-end") {
		t.Fatal("touch edge has arrowhead")
	}
	board := consoleTextSection(t, js, "function graphBoard()", "async function view(")
	requireConsoleText(t, board, "state.graphHTML=''", "d.graph_tasks||[]", "V.boardGraph(nodes,d.goals.filter(g=>g.project===s.project),q,goal)")
	requireConsoleSequence(t, board, "if(html!==state.graphHTML)", "boardFocus(root,'.graph-node[data-task]')", "root.innerHTML=html;state.graphHTML=html", "focusBoard(root,focus,'.graph-node[data-task]')", "markSelected()")
	if strings.Contains(board, "innerHTML!==") || strings.Contains(board, "before") || strings.Contains(graph, "t.before") {
		t.Fatal("graph uses unreduced dependencies or compares live DOM with selected classes")
	}
	mark := consoleTextSection(t, js, "function markSelected()", "function engineReached(")
	requireConsoleText(t, mark, "tr[data-task],.graph-node[data-task]", "classList.toggle('selected',tr.dataset.task===state.selected)")
	keys := consoleTextSection(t, js, "document.addEventListener('keydown'", "$('search').oninput")
	requireConsoleText(t, keys, "event.key==='Enter'", "matches('tr[data-task],.graph-node[data-task]')", "openTask(event.target.dataset.task)")
	requireConsoleText(t, css, ".graph-edge.cross{stroke:var(--accent);stroke-dasharray:5 4}", ".graph-edge.done{stroke:var(--done)}", ".graph-arrow.done{fill:var(--done)}", ".graph-arrow.cross{fill:var(--accent)}", ".graph-edge.tip{stroke-dasharray:none}", ".graph-node.selected{background:var(--selected);box-shadow:inset 0 0 0 2px var(--accent)}", ".graph-node.outside{opacity:.65}", ".graph-edge.wait{stroke:var(--muted);stroke-dasharray:3 4}")
}
