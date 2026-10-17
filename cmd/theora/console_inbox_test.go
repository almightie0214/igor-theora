package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestInboxShowsRunRequest(t *testing.T) {
	dir, s := projectStore(t)
	ref, _ := telegramAsked(t, s)
	request := newRunRequest(t, s, ref, []string{"curl", "a  b", "a\nb", "<asset>"}, "download asset\n"+strings.Repeat("a long reason that wraps across lines  ", 30)+"\nthird line\nfourth line: check before approval")
	inbox := consoleInboxOf(t, s, dir)
	found := 0
	for _, row := range inbox {
		if row["kind"] != "run_request" {
			continue
		}
		found++
		argv, _ := json.Marshal(request.Argv)
		if row["argv"] != string(argv) || row["text"] != request.Reason || row["seq"] != float64(request.Seq) || row["title"] != "🔧 명령 승인 T-4 | task" {
			t.Fatal(row)
		}
	}
	if found != 1 {
		t.Fatal(inbox)
	}
	checkRunRequestRender(t, inbox)
	if err := s.ApproveRun(context.Background(), ref, request.Seq, true, "human"); err != nil {
		t.Fatal(err)
	}
	for _, row := range consoleInboxOf(t, s, dir) {
		if row["kind"] == "run_request" {
			t.Fatal("decided request remains", row)
		}
	}
}

func TestConsoleInboxDropsResolvedMaestro(t *testing.T) {
	t.Parallel()
	t.Run("escalate", consoleInboxEscalateResolves)
	t.Run("limit", consoleInboxLimitReached)
	t.Run("decision", consoleInboxDecisionUntilDone)
	t.Run("done", consoleInboxDoneDropsBoth)
}

func consoleInboxEscalateResolves(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which branch?", 1)
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","reason":"Human choice"}`)
	handed := consoleInboxOf(t, s, dir)
	if len(handed) != 2 || handed[0]["kind"] != "needs_input" || handed[1]["kind"] != "maestro" {
		t.Fatalf("handed inbox: %+v", handed)
	}
	if err := s.Answer(context.Background(), ref, "use text", "human"); err != nil {
		t.Fatal(err)
	}
	if n := len(consoleInboxOf(t, s, dir)); n != 0 {
		t.Fatalf("ready inbox length %d", n)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	consoleFailRun(t, s, "t", "implement", 2, graph.NeedsInput)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Again?", MaxAttempts: 1})
	finishConsoleMaestro(t, s, "t", `{"action":"escalate","to":"human","reason":"Human choice"}`)
	finishConsoleMaestro(t, s, "t", `{"action":"reply","text":"Waiting for human"}`)
	again := consoleInboxOf(t, s, dir)
	if len(again) != 1 || again[0]["kind"] != "needs_input" {
		t.Fatalf("reblock inbox: %+v", again)
	}
}

func consoleInboxLimitReached(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	id := consoleNeedsInput(t, s, ref, "Which?", 1)
	if err := s.AppendEvent(context.Background(), id, "note", `{"maestro":"limit reached"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	inbox := consoleInboxOf(t, s, dir)
	if len(inbox) != 2 || inbox[1]["text"] != "limit reached" {
		t.Fatalf("limit inbox: %+v", inbox)
	}
}

func consoleInboxDecisionUntilDone(t *testing.T) {
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which?", 1)
	if err := s.Answer(context.Background(), ref, "설계대로 진행\n상세", "maestro"); err != nil {
		t.Fatal(err)
	}
	finishConsoleMaestro(t, s, "t", `{"action":"answer","text":"설계대로 진행\n상세"}`)
	open := consoleInboxOf(t, s, dir)
	if len(open) != 1 || open[0]["kind"] != "decision" {
		t.Fatalf("decision inbox: %+v", open)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	if n := len(consoleInboxOf(t, s, dir)); n != 0 {
		t.Fatalf("done decision inbox length %d", n)
	}
}

func consoleInboxDoneDropsBoth(t *testing.T) {
	dir, s := projectStore(t)
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"spec","tasks":[{"id":"esc","title":"esc","spec":"spec","touches":["esc.txt"]},{"id":"ans","title":"ans","spec":"spec","touches":["ans.txt"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"esc", "ans"} {
		ref := graph.TaskRef{GoalID: "g", ID: id}
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	}
	finishConsoleMaestro(t, s, "esc", `{"action":"escalate","reason":"stale"}`)
	finishConsoleMaestro(t, s, "ans", `{"action":"answer","text":"stale"}`)
	notices, err := s.MaestroNotices(context.Background(), "g")
	if err != nil || len(notices) != 2 {
		t.Fatal(notices, err)
	}
	if n := len(consoleInboxOf(t, s, dir)); n != 0 {
		t.Fatalf("done inbox length %d", n)
	}
}

func consoleNeedsInput(t *testing.T, s *store.Store, ref graph.TaskRef, question string, round int) int64 {
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	id := consoleFailRun(t, s, ref.ID, "implement", round, graph.NeedsInput)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: question, MaxAttempts: 1})
	return id
}

func consoleFailRun(t *testing.T, s *store.Store, task, stage string, round int, failure graph.Failure) int64 {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: task, Attempt: 1, Round: round, Stage: stage, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "failed", failure, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func finishConsoleMaestro(t *testing.T, s *store.Store, task, result string) {
	id, err := s.StartRun(context.Background(), store.Run{GoalID: "g", TaskID: task, Attempt: 1, Round: 1, Stage: "maestro", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id, "succeeded", "", result, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func noticeDesignerEscalate(t *testing.T, s *store.Store) int64 {
	id := seedRun(t, s, "maestro", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"escalate","to":"designer","reason":"Design choice"}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return id
}

func startNoticeConsult(t *testing.T, s *store.Store, origin int64) int64 {
	id := seedRun(t, s, "maestro", 1)
	if err := s.RecordMaestroTrigger(context.Background(), id, "consult", 0, time.Now(), origin); err != nil {
		t.Fatal(err)
	}
	return id
}

func finishNoticeConsult(t *testing.T, s *store.Store, id int64) {
	if err := s.FinishConsultReply(context.Background(), id, `{"action":"reply","text":"설계대로 경로 추가\n근거 §2"}`, store.Usage{}, "설계대로 경로 추가\n근거 §2"); err != nil {
		t.Fatal(err)
	}
}

func TestInboxShowsConsultDecision(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	consoleNeedsInput(t, s, ref, "Which path?", 1)
	origin := noticeDesignerEscalate(t, s)
	if inbox := consoleInboxOf(t, s, dir); len(inbox) != 0 {
		t.Fatal("pending consultation reached inbox", inbox)
	}
	id := startNoticeConsult(t, s, origin)
	if inbox := consoleInboxOf(t, s, dir); len(inbox) != 0 {
		t.Fatal("running consultation reached inbox", inbox)
	}
	finishNoticeConsult(t, s, id)
	for _, next := range []bool{false, true} {
		if next {
			seedRun(t, s, "maestro", 1)
		}
		inbox := consoleInboxOf(t, s, dir)
		var decisions []consoleRow
		for _, row := range inbox {
			if row["kind"] == "decision" {
				decisions = append(decisions, row)
			}
		}
		if len(inbox) != 1 || len(decisions) != 1 || decisions[0]["title"] != "🧭 설계자 결정" || decisions[0]["text"] != "설계대로 경로 추가" || decisions[0]["run"] != float64(id) {
			t.Fatalf("next=%v inbox=%+v", next, inbox)
		}
		checkInboxDecisionRender(t, inbox)
	}
	if err := s.Answer(context.Background(), ref, "Continue", "maestro"); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	if inbox := consoleInboxOf(t, s, dir); len(inbox) != 0 {
		t.Fatal(inbox)
	}
}

func checkRunRequestRender(t *testing.T, inbox []consoleRow) {
	data, err := json.Marshal(consoleRow{"inbox": inbox, "tasks": []consoleRow{}})
	if err != nil {
		t.Fatal(err)
	}
	css, err := json.Marshal(mustConsoleAsset(t, "console.css"))
	if err != nil {
		t.Fatal(err)
	}
	script := mustConsoleAsset(t, "console.js")
	paint := consoleScriptRange(t, script, "const inboxTitle=", "function quotas()")
	send := consoleScriptRange(t, script, "async function sendAction(action,button)", "const tableSizing")
	runDesignJS(t, `import assert from 'node:assert/strict';
import * as V from './console/views.js';
const nodes={'inbox':{},'inbox-count':{}}, $=id=>nodes[id];
const data=`+string(data)+`, css=`+string(css)+`;
const sent=[];const post=async(path,body)=>{sent.push({path,body});return {status:200};};
`+paint+send+`
paintInbox(data);
const request=data.inbox.find(n=>n.kind==='run_request');
assert.ok(JSON.parse(request.argv).includes('a  b'));
assert.equal(request.text.split('\n').length,4);
assert.ok(request.text.length>1000);
// Bind the rendered content to the actual whitespace-preserving, unclamped CSS.
const blocks=[...nodes.inbox.innerHTML.matchAll(/<pre data-user class="source-text">([\s\S]*?)<\/pre>/g)].map(m=>m[1]);
assert.equal(blocks[0],V.esc(request.argv));
assert.equal(blocks[1],V.esc(request.text));
assert.ok(nodes.inbox.innerHTML.includes('data-source="argv"'));
const preRule=css.match(/^pre\{([^}]*)\}/m)[1];
assert.match(preRule, /white-space:pre-wrap(?:;|$)/);
assert.match(preRule, /overflow-wrap:anywhere(?:;|$)/);
assert.doesNotMatch(preRule, /line-clamp|height:|overflow:(?:hidden|clip)/);
assert.match(css, /#inbox\{[^}]*overflow:auto/);
assert.ok(nodes.inbox.innerHTML.includes('<strong data-user class="inbox-title">명령 승인 T-4 | task</strong>'));
const buttons=[...nodes.inbox.innerHTML.matchAll(/<button[^>]*data-action="approve-command"[^>]*>/g)].map(m=>m[0]);
assert.equal(buttons.length,2);
for(const html of buttons){
 const attrs=Object.fromEntries([...html.matchAll(/data-([\w-]+)="([^"]*)"/g)].map(m=>[m[1],m[2]]));
 await sendAction(attrs.action,{dataset:{goal:attrs.goal,taskId:attrs['task-id'],seq:attrs.seq,approve:attrs.approve}});
}
assert.deepEqual(sent,[false,true].map(approve=>({path:'/task/approve_run',body:{goal:'g',task:'t',seq:request.seq,approve}})));
`)
}

func checkInboxDecisionRender(t *testing.T, inbox []consoleRow) {
	data, err := json.Marshal(consoleRow{"inbox": inbox, "tasks": []consoleRow{}})
	if err != nil {
		t.Fatal(err)
	}
	paint := consoleScriptRange(t, mustConsoleAsset(t, "console.js"), "const inboxTitle=", "function quotas()")
	runDesignJS(t, `import assert from 'node:assert/strict';
import * as V from './console/views.js';
const nodes={'inbox':{},'inbox-count':{}};
const $=id=>nodes[id];
`+paint+`
paintInbox(`+string(data)+`);
assert.match(nodes.inbox.innerHTML, /inbox-kind">설계자 결정</);
assert.match(nodes.inbox.innerHTML, /inbox-body">설계대로 경로 추가</);
assert.doesNotMatch(nodes.inbox.innerHTML, /🧭 Maestro 결정/);
`)
}

func consoleInboxOf(t *testing.T, s *store.Store, dir string) []consoleRow {
	var d consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
		t.Fatal(err)
	}
	return d.Inbox
}
