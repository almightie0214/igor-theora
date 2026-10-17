package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestConsoleLabelsUseSeq(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")
	views := servedConsoleText(t, h, "/static/views.js")
	js := servedConsoleText(t, h, "/static/console.js")
	labels := consoleTextSection(t, views, "export function taskLabel", "export const taskLink")
	requireConsoleText(t, labels, "`T-${task.seq}`", "`G-${goal.seq}`", "`${number} | ${task.title}`", "`${number} | ${goal.title}`")
	row := consoleTextSection(t, views, "export function taskRow", "export function detailFacts")
	requireConsoleText(t, row, "goalCell(t)", "taskCell(t)", "taskLabel(dep,false)", "dep.project===t.project && dep.goal+'/'+dep.id===(id.includes('/')?id:t.goal+'/'+id)", "refLabel(", "'선행 대기: '")
	facts := consoleTextSection(t, views, "export function detailFacts", "export function eventChip")
	requireConsoleText(t, facts, "goalLabel({seq:task.goal_seq,id:task.goal})", "taskLabel(task)", "${processText(task.attempt,task.round)}", "'재시도'")
	done := consoleTextSection(t, views, "export function doneTable", "export function usageSummary")
	requireConsoleText(t, done, "goalCell(t)", "taskCell(t)")
	requireConsoleText(t, views, "goalLabel(g,true)")
	requireConsoleText(t, js, "V.taskLabel(task||{...n,id:n.task,title:n.task_title||inboxTitle(n)})", "d.tasks.find(t=>t.goal===n.goal && t.id===n.task)", "V.detailFacts(task)")
	for _, old := range []string{"${V.esc(n.goal+'/'+n.task)}</span>", "${V.esc(V.taskKey(task))}</small>", "${esc(t.goal)}</small>", "${esc(t.id)}</td>"} {
		if strings.Contains(views+js, old) {
			t.Fatalf("slug display outside overview: %s", old)
		}
	}
}

func TestDetailOverviewShowsSlug(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	var snap struct{ Tasks []consoleRow }
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Tasks) != 1 || snap.Tasks[0]["goal"] != "g" || snap.Tasks[0]["id"] != "t" || snap.Tasks[0]["seq"] != float64(4) || snap.Tasks[0]["goal_seq"] != float64(4) {
		t.Fatalf("snapshot task identity: %+v", snap.Tasks)
	}
	views := mustConsoleAsset(t, "views.js")
	overview := consoleTextSection(t, views, "export function taskOverviewData", "export function roleEntryBadge")
	requireConsoleText(t, overview, "['왜'", "['무엇을'", "['어떻게'", "['누가'", "['언제'", "['어디서'", "esc(t.goal+'/'+t.id)", "t.related", "taskLink(task)", "links(t.before)", "links(t.after)", "<details>", "${md(t.spec)}", "merged_commit", "uncached 입력")
	requireConsoleText(t, mustConsoleAsset(t, "console.css"), "grid-template-columns:120px minmax(0,1fr)", ".btn-danger{border-color:var(--danger-text);color:var(--danger-text)}")
}

func TestBoardTableMarkup(t *testing.T) {
	t.Parallel()
	views := mustConsoleAsset(t, "views.js")
	js := mustConsoleAsset(t, "console.js")
	css := mustConsoleAsset(t, "console.css")
	table := consoleTextSection(t, views, "export function boardTable", "export function groupRow")
	requireConsoleText(t, table, "tableFrame('board','board')")
	frame := mustConsoleAsset(t, "table.js")
	if strings.Count(frame, "<table") != 1 {
		t.Fatal("shared frame must have exactly one table")
	}
	requireConsoleText(t, frame, "board:['id','task','goal','stage','actions']", "<tbody>${rows}</tbody>")
	board := consoleTextSection(t, js, "function board()", "async function view")
	requireConsoleText(t, board, "V.boardTable()", "['pending','ready','running','blocked']", "document.createElement('tr')", "group.className='group'", "group.hidden=!tasks.length", "row.hidden=collapsed", "V.taskRow(t,boardData().tasks,state.snapshot.control,state.snapshot.engine.state)")
	requireConsoleText(t, views, `data-group="${status}"`, "aria-expanded", "chevron(collapsed)", "taskID(t)", "clip ${cls}", `title="${esc(text)}"`)
	requireConsoleText(t, js, "event.target.closest('[data-group]')", "row.dataset.collapsed", "if (row.innerHTML!==html) row.innerHTML=html")
	requireConsoleText(t, css, "tr.group td", ".table-scroll{", "overflow-x:auto", ".full-title:is(:hover,:focus)", "#detail{flex:0 0 var(--panel-width,50%)", "min-width:420px", "@container (width < 900px){#detail,#page-detail{position:absolute;inset:0;width:100%")
	for _, old := range []string{".group>summary", "group[open]", "group-blocked>summary", "class=\"task-card\"", "class=\"status-card\"", "group=document.createElement('details')"} {
		if strings.Contains(views+js+css, old) {
			t.Fatalf("status card markup remains: %s", old)
		}
	}
}

func TestConsoleDetailRelatedAndDone(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"s","tasks":[{"id":"a","title":"First","spec":"s","touches":["a.txt"]},{"id":"b","title":"Second","spec":"s","touches":["b.txt"],"deps":["a"]}]}`)
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "0123456789abcdef"})
	var detail struct {
		GoalSeq int          `json:"goal_seq"`
		Related []consoleRow `json:"related"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/task/g/b")), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.GoalSeq != 4 || len(detail.Related) != 2 || detail.Related[0]["seq"] != float64(4) || detail.Related[0]["title"] != "First" || detail.Related[0]["status"] != "done" {
		t.Fatalf("completed predecessor: %+v", detail)
	}
	if _, err := s.CloseGoal(context.Background(), "g", "stop", "human"); err != nil {
		t.Fatal(err)
	}
	var done struct{ Rows []consoleRow }
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/done")), &done); err != nil {
		t.Fatal(err)
	}
	if len(done.Rows) != 1 || done.Rows[0]["goal_seq"] != float64(4) || done.Rows[0]["closed"] != true || done.Rows[0]["seq"] != float64(4) {
		t.Fatalf("closed goal done identity: %+v", done.Rows)
	}
	view := consoleTextSection(t, mustConsoleAsset(t, "views.js"), "export function doneTable", "export function usageSummary")
	requireConsoleText(t, view, "tableFrame('done','',rows,{...order,arrow:icons.down})", `data-col="attempt"`, `data-col="commit"`, `data-col="completed"`, "(t.merged_commit||'').slice(0,12)", "timeTag(t.updated_at)", "stamp(t.updated_at)", "${start}–${end} / ${data.total}", "(data.page-1)*50+1", `id="prev"`, `id="next"`, `data-task=`, `tabindex="0"`, `role="button"`)
}

func TestConsoleInboxLabelsCarrySeq(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which branch?", 1)
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","reason":"Human choice"}`)
	var snapshot struct{ Inbox []consoleRow }
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Inbox) != 2 {
		t.Fatal(snapshot.Inbox)
	}
	for _, notice := range snapshot.Inbox {
		title := notice["title"]
		if notice["task_title"] != nil {
			title = notice["task_title"]
		}
		if notice["seq"] != float64(4) || title != "task" || notice["goal"] != "g" || notice["task"] != "t" {
			t.Fatalf("inbox task label identity: %+v", notice)
		}
	}
	if err := s.Answer(context.Background(), ref, "use branch", "maestro"); err != nil {
		t.Fatal(err)
	}
	finishConsoleMaestro(t, s, "t", `{"action":"answer","text":"use branch"}`)
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Inbox) != 1 || snapshot.Inbox[0]["kind"] != "decision" || snapshot.Inbox[0]["seq"] != float64(4) || snapshot.Inbox[0]["task_title"] != "task" {
		t.Fatalf("decision task label identity: %+v", snapshot.Inbox)
	}
}

func TestConsoleDetailLogAndDraftMarkup(t *testing.T) {
	t.Parallel()
	js := mustConsoleAsset(t, "console.js")
	views := mustConsoleAsset(t, "views.js")
	css := mustConsoleAsset(t, "console.css")
	html := mustConsoleAsset(t, "index.html")
	requireConsoleText(t, html, `<button id="raw" class="icon-btn" type="button" aria-pressed="false" aria-label="원본 보기">`)
	requireConsoleText(t, js, `<details id="task-compose">`, `class="compose-row"`, `<textarea id="task-message" rows="3"`, `data-action="answer"`, `data-action="tell"`)
	requireConsoleText(t, js, "raw.getAttribute('aria-pressed')", "raw.setAttribute('aria-pressed'", "V.eventChip(e)", "box.append(section)", "state.after=Math.max(state.after,drawLogRun(section,run,key))", "box.scrollTop=bottom?box.scrollHeight:top")
	if strings.Contains(js, "$('raw').checked") {
		t.Fatal("raw button still uses checkbox state")
	}
	requireConsoleText(t, css, "#detail-log{", "border-radius:8px;background:var(--bg)", ".run-heading{", "height:32px", "background:var(--bg-sub)", "font-weight:500", ".run-open .run-heading{background:var(--bg-sub)", ".kind-start", ".kind-model", ".kind-note", ".kind-error")
	requireConsoleText(t, views, "e.kind==='stage_start'", "['model_request','model_response']", "e.kind==='note'", "e.kind==='needs_input'")
	updates := consoleTextSection(t, js, "function taskFacts", "async function loadLog")
	requireConsoleText(t, updates, "if(facts.innerHTML!==html)", "$('task-message').value", "$('overview-data')", "data.innerHTML!==html", "data.querySelector('details').open=open")
	if strings.Contains(updates, "detail-heading').innerHTML") || strings.Contains(updates, "detail-overview').innerHTML") || strings.Contains(updates, "close-reason") {
		t.Fatal("snapshot update must not replace draft inputs")
	}
}
