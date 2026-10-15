package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Geometry assertions live in console_graph_test.mjs and consume the same
// modules as the UI. These Go checks cover HTTP delivery and SVG/CSS contracts.
func TestConsoleGraphRouteAsset(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/graph.js", nil))
	if r.Code != http.StatusOK || r.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("graph asset: status=%d MIME=%q body=%s", r.Code, r.Header().Get("Content-Type"), r.Body.String())
	}
	if r.Body.String() != mustConsoleAsset(t, "graph.js") {
		t.Fatal("HTTP graph asset differs from embedded module")
	}
	if !uiKnownPath("/static/graph.js") {
		t.Fatal("graph module is not a known UI path")
	}
	requireConsoleText(t, mustConsoleAsset(t, "views.js"), "import {graphLayout,graphRoutes} from './graph.js'")
	r = httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/console_graph_test.mjs", nil))
	if r.Code != http.StatusNotFound {
		t.Fatalf("fixture must not be publicly served: %d", r.Code)
	}
}

func TestConsoleGraphGoalScroll(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	groups := consoleTextSection(t, views, "export function graphGroups(", "export function boardGraph(")
	requireConsoleText(t, groups, "!['done','closed'].includes(g.status)", "(!goal || g.id===goal)", "nodes.filter(t=>t.goal===g.id && t.project===g.project)", "q && !own.some(t=>taskMatches(t,q))", "new Set(own.flatMap", "...(t.links||[])", "...(t.waits||[])", "byID.get(id)", "t && t.goal!==g.id", "{...t,links:[],waits:[]}")
	graph := consoleTextSection(t, views, "function graphGoal(", "export function eventChip(")
	requireConsoleText(t, graph, "graphLayout(nodes,[g],true)", "marker=`graph-arrow-${namespace}${index}`", "const origin=goals.find(origin=>origin.id===t.goal)", "G-${origin?.seq ?? t.goal_seq} · ${taskLabel(t,false)}", "origin?.title || t.goal_title || t.goal", "data-task=\"${esc(taskKey(t))}\"", "data-status=\"${esc(t.status)}\"")
	requireConsoleSequence(t, graph, `data-graph-goal="${esc(goalKey(g))}">${heading}`, `class="graph-scroll" data-graph-scroll="${esc(goalKey(g))}"`, "<svg", "${edges}${cards}</svg></div></section>")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, "#stage{flex:1;display:flex;min-height:0;min-width:0;overflow:hidden", "#content-wrap{flex:1;min-width:0;min-height:0;overflow:auto}", ".board-graph{width:100%;max-width:100%;min-width:0}", ".graph-goal{min-width:0;max-width:100%", ".graph-scroll{width:100%;max-width:100%;min-width:0;overflow-x:auto}", ".board-graph svg{display:block}", ".graph-label .clip{min-width:0;max-width:100%}")
}

func TestConsoleGraphGoalRefresh(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	board := consoleTextSection(t, js, "function graphBoard()", "async function view(")
	requireConsoleSequence(t, board, "V.graphNodes(all,goal,q)", "V.boardGraph(nodes,d.goals.filter(g=>g.project===s.project),q,goal)", "if(html!==state.graphHTML)", "const focus=boardFocus(root,'.graph-node[data-task]')", "const scrolls=new Map(", "[el.dataset.graphScroll,el.scrollLeft]", "root.innerHTML=html;state.graphHTML=html", "for(const el of root.querySelectorAll('[data-graph-scroll]'))el.scrollLeft=scrolls.get(el.dataset.graphScroll)||0", "focusBoard(root,focus,'.graph-node[data-task]')", "markSelected()")
	focus := consoleTextSection(t, js, "function boardFocus(", "function goalBoard()")
	requireConsoleText(t, focus, "goal:focused.closest('[data-graph-goal]')?.dataset.graphGoal", "el.dataset.task===focus.task", "el.closest('[data-graph-goal]')?.dataset.graphGoal===focus.goal", "target?.focus({preventScroll:true})")
	if strings.Contains(board, "localStorage") || strings.Contains(board, "root.innerHTML!==") {
		t.Fatal("scroll is persisted or graph compares the selected live DOM")
	}
	click := consoleTextSection(t, js, "const task=event.target.closest('[data-task]')", "$('search').oninput")
	requireConsoleText(t, click, "openTask(task.dataset.task)", "event.key==='Enter'", ".graph-node[data-task]", "openTask(event.target.dataset.task)")
	mark := consoleTextSection(t, js, "function markSelected()", "function engineReached(")
	requireConsoleText(t, mark, "querySelectorAll('tr[data-task],.graph-node[data-task]')", "classList.toggle('selected',tr.dataset.task===state.selected)")
}

func TestConsoleGraphRouteMarkup(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	graph := consoleTextSection(t, views, "export function boardGraph(", "export function eventChip(")
	requireConsoleText(t, graph, `refX="8" refY="4" orient="auto"`, `markerUnits="userSpaceOnUse"`, `d="M 0 0 L 8 4 L 0 8 Z"`, `id="${marker}-${tone}"`, `url(#${marker}-${e.tone})`, "e.cross?' cross':''", "e.done?' done':''", "${e.tail}")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, ".graph-edge.done{stroke:var(--done)}", ".graph-arrow.done{fill:var(--done)}", ".graph-edge.tip{stroke-dasharray:none}")
	if strings.Contains(css, "border-left-color:") || strings.Contains(graph, "refX=\"7\"") {
		t.Fatal("obsolete one-sided card border or detached arrow reference")
	}
}
