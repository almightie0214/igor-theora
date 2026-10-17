package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Executable geometry and DOM assertions use the shipped modules and fixed ELK.
func TestConsoleGraphRouteAsset(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	for _, asset := range []struct{ name, media string }{
		{"graph.js", "text/javascript; charset=utf-8"}, {"elk.bundled.js", "text/javascript; charset=utf-8"}, {"elk-license.txt", "text/plain; charset=utf-8"},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/"+asset.name, nil))
		if r.Code != http.StatusOK || r.Header().Get("Content-Type") != asset.media || r.Body.String() != mustConsoleAsset(t, asset.name) {
			t.Fatalf("%s: status=%d MIME=%s", asset.name, r.Code, r.Header().Get("Content-Type"))
		}
		if !uiKnownPath("/static/" + asset.name) {
			t.Fatal("not known", asset.name)
		}
	}
	bundle := mustConsoleAsset(t, "elk.bundled.js")
	if len(bundle) != 1609707 || fmt.Sprintf("%x", sha256.Sum256([]byte(bundle))) != "1222e44f953ce7746af23801e723708f8e6f436b8b377a6a5fc7552f34a307b3" {
		t.Fatal("fixed ELK bytes changed")
	}
	requireConsoleText(t, mustConsoleAsset(t, "elk-license.txt"), "0.12.0", "Eclipse Public License", "1222e44f953ce7746af23801e723708f8e6f436b8b377a6a5fc7552f34a307b3")
	requireConsoleSequence(t, mustConsoleAsset(t, "index.html"), `src="/static/elk.bundled.js"`, `type="module" src="/static/console.js"`)
	requireConsoleText(t, mustConsoleAsset(t, "views.js"), "import {card,graphLayout,graphRoutes} from './graph.js'")
	for _, path := range []string{"console_graph_test.mjs", "elk.js", "unknown.txt"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "http://localhost:1234/static/"+path, nil))
		if r.Code != http.StatusNotFound {
			t.Fatalf("unknown asset served: %s %d", path, r.Code)
		}
	}
}

func TestConsoleGraphGoalScroll(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	groups := consoleTextSection(t, views, "export function graphGroups(", "export async function boardGraph(")
	requireConsoleText(t, groups, "!['done','closed'].includes(g.status)", "nodes.filter(t=>t.goal===g.id && t.project===g.project)", "q && !own.some(t=>taskMatches(t,q))", "new Set(own.flatMap", "...(t.links||[])", "...(t.waits||[])", "byID.get(id)", "t && t.goal!==g.id", "{...t,links:[],waits:[]}")
	graph := consoleTextSection(t, views, "async function graphGoal(", "export function eventChip(")
	requireConsoleText(t, graph, "await graphLayout(nodes,g,cache)", "marker=`graph-arrow-${namespace}${index}`", "const origin=goals.find(origin=>origin.id===t.goal)", "G-${origin?.seq ?? t.goal_seq} · ${taskLabel(t,false)}", "origin?.title || t.goal_title || t.goal", `data-task="${esc(taskKey(t))}"`, `data-status="${esc(t.status)}"`)
	requireConsoleSequence(t, graph, `data-graph-goal="${esc(goalKey(g))}">${heading}`, `class="graph-scroll" data-graph-scroll="${esc(goalKey(g))}"`, "<svg", "${edges}", `class="graph-overlay"`, "${cards}</svg></div></section>")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, "#stage{flex:1;display:flex;min-height:0;min-width:0;overflow:hidden", "#content-wrap{flex:1;min-width:0;min-height:0;overflow:auto}", ".board-graph{width:100%;max-width:100%;min-width:0}", ".graph-goal{min-width:0;max-width:100%", ".graph-scroll{width:100%;max-width:100%;min-width:0;overflow-x:auto}", ".board-graph svg{display:block}", ".graph-label .clip{min-width:0;max-width:100%}")
}

func TestConsoleGraphGoalRefresh(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	board := consoleTextSection(t, js, "async function graphBoard()", "function paintGraphSelection()")
	requireConsoleSequence(t, board, "const work=sources.map(", "V.graphNodes(all,q)", "V.boardGraph(nodes,goals,q,state.graphCache)", "await Promise.all(work)", "if(!current())return", "if(html!==state.graphHTML)", "const focus=boardFocus(root,'.graph-node[data-task]')", "const scrolls=new Map(", "[el.dataset.graphScroll,el.scrollLeft]", "root.innerHTML=html;state.graphHTML=html", "for(const el of root.querySelectorAll('[data-graph-scroll]'))el.scrollLeft=scrolls.get(el.dataset.graphScroll)||0", "focusBoard(root,focus,'.graph-node[data-task]')", "markSelected();paintGraphSelection()")
	requireConsoleText(t, board, "generation===state.graphSerial", "serial===state.serial", "snapshot===state.snapshot", "root===$('board-graph')", "screen==='tasks'", "state.boardView==='graph'", "scope===JSON.stringify", "state.graphCache.delete(key)", "if(current())")
	focus := consoleTextSection(t, js, "function boardFocus(", "function goalBoard()")
	requireConsoleText(t, focus, "goal:focused.closest('[data-graph-goal]')?.dataset.graphGoal", "el.dataset.task===focus.task", "el.closest('[data-graph-goal]')?.dataset.graphGoal===focus.goal", "target?.focus({preventScroll:true})")
	if strings.Contains(board, "localStorage") || strings.Contains(board, "root.innerHTML!==") {
		t.Fatal("persisted scroll or live DOM comparison")
	}
	click := consoleTextSection(t, js, "const task=event.target.closest('[data-task]')", "$('search').oninput")
	requireConsoleText(t, click, "openTask(task.dataset.task)", "selectGraphNode(task)", "event.key==='Enter'", ".graph-node[data-task]", "openTask(event.target.dataset.task)", "event.key==='Escape'", "['Enter',' ']")
	mark := consoleTextSection(t, js, "function markSelected()", "function engineReached(")
	requireConsoleText(t, mark, "querySelectorAll('tr[data-task]')", "classList.toggle('selected',tr.dataset.task===state.selected)")
}

func TestConsoleGraphRouteMarkup(t *testing.T) {
	t.Parallel()
	graph := consoleTextSection(t, mustConsoleAsset(t, "views.js"), "export async function boardGraph(", "export function eventChip(")
	requireConsoleText(t, graph, `refX="8" refY="4" orient="auto"`, `markerUnits="userSpaceOnUse"`, `d="M 0 0 L 8 4 L 0 8 Z"`, `id="${marker}-${tone}"`, `url(#${marker}-${e.tone})`, "e.cross?' cross':''", "e.done?' done':''", "${e.tail}", `data-edge-source="${esc(taskKey(e.source.t))}"`, `aria-pressed="false"`, "'highlight'")
	css := mustConsoleAsset(t, "console.css")
	requireConsoleText(t, css, ".graph-edge{fill:none;stroke:var(--line-strong);stroke-width:1}", ".graph-arrow{fill:var(--line-strong)}", ".graph-edge.tip{stroke-dasharray:none}", ".graph-overlay{pointer-events:none}", ".graph-highlight{fill:none;stroke:var(--accent)", ".graph-arrow.highlight{fill:var(--accent)}")
	if strings.Contains(css, "border-left-color:") || strings.Contains(graph, `refX="7"`) {
		t.Fatal("one-sided card border or detached arrow")
	}
	selection := consoleTextSection(t, mustConsoleAsset(t, "console.js"), "function paintGraphSelection()", "async function routeDetail()")
	requireConsoleText(t, selection, "group.dataset.graphGoal!==state.graphPick?.goal", "edge.dataset.edgeSource!==state.graphPick.task && edge.dataset.edgeTarget!==state.graphPick.task", "edge.cloneNode(true)", "layer.replaceChildren()", "layer.append(copy)", "layer.dataset.marker", "n.setAttribute('aria-pressed'", "state.graphPick=null")
}
