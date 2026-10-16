package main

import (
	"strings"
	"testing"
)

// Embedded-source contracts; browser layout is checked after integration.
func TestConsoleToggleInPlace(t *testing.T) {
	t.Parallel()
	css := mustConsoleAsset(t, "console.css")
	js := mustConsoleAsset(t, "console.js")
	requireConsoleSequence(t, css,
		"#quota-list{position:absolute;left:0;right:0;bottom:calc(100% + 6px);max-height:42vh;overflow:auto;background:var(--bg);border:1px solid var(--line);border-radius:10px;box-shadow:0 8px 24px #0000001f;z-index:7;padding:8px}",
		"body.collapsed #quota-list{position:absolute;left:48px;bottom:8px;width:320px;")
	requireConsoleText(t, css, ".side-head{display:flex;align-items:center;justify-content:space-between;gap:8px}", "#collapse{flex:none}", ".run-toggle{min-width:78px}")
	requireConsoleSequence(t, css, ".graph-node.match{outline:2px dashed var(--accent);outline-offset:-2px}", ".graph-node.selected{")
	for _, old := range []string{
		"#quota-list{max-height:42vh;overflow:auto}",
		"#collapse{order:-1}",
		".graph-node.match{box-shadow:",
	} {
		if strings.Contains(css, old) {
			t.Fatal("obsolete moving or clipped style:", old)
		}
	}
	tools := consoleTextSection(t, js, "function boardTools()", "function goalFold(")
	if strings.Contains(tools, "$('search')") {
		t.Fatal("board view controls change search visibility")
	}
	apply := consoleTextSection(t, js, "function applyRoute(", "async function leaveSettings()")
	requireConsoleText(t, apply, "$('search').hidden=!['tasks','done'].includes(screen);")
	if strings.Contains(apply, "state.boardView==='graph'") {
		t.Fatal("graph route hides search")
	}
	board := consoleTextSection(t, js, "function graphBoard()", "async function view(")
	requireConsoleSequence(t, board, "q=state.query.toLowerCase()", "V.graphNodes(all,goal,q)", "V.boardGraph(nodes,goals,q,goal,state.graphCache)", "V.empty(q?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.')")
}

func TestConsoleGraphSearch(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	js := mustConsoleAsset(t, "console.js")
	matches := consoleTextSection(t, views, "export function taskMatches(", "export function graphNodes(")
	requireConsoleText(t, matches, "return `${t.project_name||''} ${t.goal} ${t.goal_title||''} ${taskLabel(t)} ${t.id} ${t.spec||''}`.toLowerCase().includes(q);")
	nodes := consoleTextSection(t, views, "export function graphNodes(", "export async function boardGraph(")
	requireConsoleSequence(t, nodes,
		"export function graphNodes(all,goal,q='')",
		"if(!goal && !q)return all",
		"const goals=new Set(all.filter(t=>(!goal||t.goal===goal) && taskMatches(t,q)).map(t=>t.goal))",
		"const own=all.filter(t=>goals.has(t.goal))",
		"const refs=new Set(own.flatMap(t=>[...(t.links||[]),...(t.waits||[])].map(id=>graphRef(t,id))))",
		"return all.filter(t=>goals.has(t.goal) || refs.has(taskKey(t)))")
	graph := consoleTextSection(t, views, "export async function boardGraph(", "export function eventChip(")
	requireConsoleText(t, graph, "export async function boardGraph(nodes,goals,q='',goal='',cache=new Map())", "q && taskMatches(t,q)?' match':''", "${nodeClass} data-task=")
	buttons := consoleTextSection(t, js, "function runButtons(", "const HOLD_MS")
	requireConsoleSequence(t, buttons,
		"const start=mode!=='running' && !covered?V.actionButton('전체 시작','run-start',",
		"let html=mode==='until'?start:'';",
		"'run-halt'",
		"html+=['running','until'].includes(mode)?V.actionButton('종료','run-stop','class=\"btn run-toggle\" '+ctrl):start;",
		"return html;")
	requireConsoleText(t, buttons, `class="btn btn-accent run-toggle"`, "['running','until','draining'].includes(mode)")
	header := consoleTextSection(t, js, "function header(", "function runButtons(")
	requireConsoleText(t, header, `const attrs='class="btn run-toggle" '`, `disabled aria-busy="true"`)
	requireConsoleSequence(t, header,
		"let html=e.next_ready || state.uiRestart!==null?V.actionButton(state.uiRestart!==null?'UI 재시작 중…':'UI 재시작'",
		"html+=pending?V.actionButton(label,action,attrs):runButtons(mode,ctrl,covered)",
		"$('engine-actions').innerHTML=html")
}
