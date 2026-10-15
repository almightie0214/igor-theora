package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

// Only terminal generation is driven by the fixture. All page sends, answer
// requests, queue mutations and snapshots go through the actual HTTP/store API.
func designChoicePage(t *testing.T) string {
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	terminal := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/test/question" {
			h.ServeHTTP(w, r)
			return
		}
		var body struct {
			Turn int64 `json:"turn"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "decode", 500)
			return
		}
		ctx := context.Background()
		run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: c.now()})
		if err == nil {
			err = s.AnswerDesignTurn(ctx, body.Turn, run, "결정해 주세요", store.DesignTurnMeta{Decision: json.RawMessage(consoleChoiceCard)}, c.now())
		}
		if err == nil {
			err = s.FinishRun(ctx, run, "succeeded", "", "null", store.Usage{}, c.now())
		}
		if err != nil {
			t.Error(err)
			http.Error(w, "terminal", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, err = w.Write([]byte(`{}`))
		if err != nil {
			t.Error(err)
		}
	})
	return designQueuePage(t, terminal) + `
 const question=async turn=>{const r=await post('/test/question',{turn});assert.equal(r.status,200);await draw();};
 const card=()=>root.querySelector('[data-choice="'+snapshot.chat.pending_choice+'"]');
 const choiceButton=()=>card().querySelector('[data-choice-send]');
 const choose=option=>card().querySelectorAll('[data-choice-option]').find(n=>n.dataset.choiceOption===option).onchange();
 const free=text=>{const n=card().querySelector('[data-choice-text]');n.value=text;n.oninput();};
 const checkDraft=()=>{assert.equal(input(),originalInput,'composer stays connected');assert.equal(input().value,'unsent original draft');assert.equal(document.getElementById('design-files').children.length,1);};
 `
}

func TestConsoleDesignChoiceClient(t *testing.T) {
	runDesignJS(t, designChoicePage(t)+`
 const old=await post('/design/send',{text:'old API without flag'});assert.equal(old.status,200);assert.equal(old.input.accepts_choices,false);
 setText('new page');await send();let snapshot=await get('/api/design/'+id);
 const source=snapshot.turns.at(-1).id;assert.equal(posts.find(p=>p.path==='/design/send'&&p.payload.text==='new page').payload.accepts_choices,true);assert.equal(snapshot.turns.at(-1).accepts_choices,true);
 await question(source);snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.pending_choice,source);assert.ok(card());
 const denied=await post('/design/send',{chat:id,text:'old tab ordinary send'});assert.equal(denied.status,409);assert.match(denied.error,/answer.*pending.*question/i);
 const other=await post('/design/send',{text:'old tab another chat'});assert.equal(other.status,200);assert.equal(other.input.accepts_choices,false);
 snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.length,1,'blocked old send must not enqueue');
 console.log('new embedded page sends true; missing flag API/old tab remains false; pending card old send 409 with question-answer guidance; other chat accepted',process.version,process.platform,process.arch);
 `)
}

func TestConsoleDesignChoiceView(t *testing.T) {
	runDesignJS(t, designChoicePage(t)+`
 setText('ask');await send();let snapshot=await get('/api/design/'+id);const source=snapshot.turns[0].id;
 const q=await post('/design/send',{chat:id,text:'keep queued',mode:'queue',request_id:'waiting',accepts_choices:true});assert.equal(q.status,200);
 const cancelled=await post('/design/send',{chat:id,text:'cancel queued',mode:'queue',request_id:'cancel',accepts_choices:true});assert.equal(cancelled.status,200);
 setText('unsent original draft');await attach('original.txt');const originalInput=input();input().selectionStart=3;input().selectionEnd=8;input().focus();
 await question(source);snapshot=await get('/api/design/'+id);checkDraft();assert.equal(document.activeElement,input());assert.equal(input().selectionStart,3);assert.equal(input().selectionEnd,8);
 assert.match(card().textContent,/추천/);assert.equal(card().querySelectorAll('[data-choice-option]').filter(n=>n.checked).length,0,'recommendation is not selected');assert.equal(choiceButton().disabled,true);assert.ok(card().querySelector('[data-choice-text]'),'free text is always available');
 for(const name of ['design-text','design-send','design-attach','design-file-input','design-mode'])assert.equal(document.getElementById(name).disabled,true,name);
 for(const kind of ['edit','now'])assert.equal(root.querySelectorAll('[data-queue-action]').find(n=>Number(n.dataset.turn)===q.turn&&n.dataset.queueAction===kind).disabled,true);
 assert.equal(document.getElementById('design-model').disabled,false,'future model settings allowed');
 const postsBeforeLock=posts.length;await send();await action(q.turn,'edit');await action(q.turn,'now');await attach('blocked.txt');assert.equal(posts.length,postsBeforeLock);checkDraft();
 await action(cancelled.turn,'cancel');snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.find(t=>t.id===cancelled.turn).delivery,'cancelled');checkDraft();
 choose('b');assert.equal(choiceButton().disabled,false);await draw();assert.equal(card().querySelectorAll('[data-choice-option]').find(n=>n.dataset.choiceOption==='b').checked,true,'polling keeps explicit selection');
 const answer=choiceButton().onclick;drop=true;await Promise.all([answer(),answer()]);assert.equal(posts.at(-1).path,'/design/choice/answer');assert.equal(posts.at(-1).payload.option_id,'b');assert.equal(posts.at(-1).payload.accepts_choices,true);const intent=structuredClone(posts.at(-1));checkDraft();
 assert.match(card().querySelector('[data-choice-error]').textContent,/미확인/);await choiceButton().onclick();assert.deepEqual(posts.at(-1),intent,'lost response retry uses identical ID and snapshot');
 snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.pending_choice,0);assert.equal(snapshot.turns.filter(t=>t.kind==='answer').length,1);assert.equal(snapshot.turns.at(-1).source_turn_id,source);assert.match(snapshot.turns.at(-1).text,/option: b/);assert.equal(input().disabled,false);checkDraft();
 assert.equal(snapshot.turns.find(t=>t.id===q.turn).delivery,'queued');const answerTurn=snapshot.turns.at(-1).id;
 // A model's next question stops the same draft again, with no inherited selection.
 await question(answerTurn);snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.pending_choice,answerTurn);assert.equal(choiceButton().disabled,true);assert.equal(card().querySelector('[data-choice-text]').value,'');checkDraft();assert.equal(input().disabled,true);
 free('가'.repeat(12000));const beforeOversize=posts.length;await choiceButton().onclick();assert.equal(posts.length,beforeOversize);assert.match(card().querySelector('[data-choice-error]').textContent,/32 KiB/);
 free('  초안삭제 r1\n원문 답  ');const textNode=card().querySelector('[data-choice-text]');textNode.oncompositionstart();const before=posts.length;await choiceButton().onclick();assert.equal(posts.length,before,'IME composition does not send');textNode.oncompositionend();
 await choiceButton().onclick();assert.equal(posts.at(-1).payload.text,'  초안삭제 r1\n원문 답  ');assert.equal(posts.at(-1).payload.option_id,undefined);
 snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.pending_choice,0);assert.match(snapshot.turns.at(-1).text,/초안삭제 r1\n원문 답  /);assert.equal(snapshot.turns.at(-1).kind,'answer');assert.equal(input().disabled,false);checkDraft();
 await send();snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.at(-1).text,'unsent original draft');assert.equal(snapshot.turns.at(-1).attachments[0].name,'original.txt');assert.equal(input().value,'');
 console.log('choice view HTTP/store: explicit selection/free text, recommendation-only, locks/cancel/model access, lost response idempotency, next card, IME guard, connected composer text/selection/attachment retained and sent after unlock',process.version,process.platform,process.arch);
 `)
}

func TestConsoleDesignChoiceLateAnswerView(t *testing.T) {
	runDesignJS(t, designChoicePage(t)+`
 setText('ask');await send();let snapshot=await get('/api/design/'+id);const source=snapshot.turns[0].id;
 setText('unsent original draft');await attach();const originalInput=input();await question(source);snapshot=await get('/api/design/'+id);
 choose('a');const late=choiceButton().onclick;
 const winner=await post('/design/choice/answer',{chat:id,source_turn_id:source,option_id:'b',request_id:'other-tab',accepts_choices:true});assert.equal(winner.status,200);
 assert.equal((await post('/test/question',{turn:winner.turn})).status,200);await late();assert.equal(statuses.at(-1),409);
 snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.pending_choice,winner.turn);assert.equal(snapshot.turns.filter(t=>t.kind==='answer').length,1);assert.equal(choiceButton().disabled,true,'stale response cannot select/answer second card');checkDraft();
 free('second answer');await choiceButton().onclick();snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.pending_choice,0);assert.equal(snapshot.turns.filter(t=>t.kind==='answer').length,2);checkDraft();
 console.log('two tabs: late duplicate 409 converges to server second card; no duplicate answer or lost composer',process.version,process.platform,process.arch);
 `)
}

func TestConsoleDesignChoicePendingReload(t *testing.T) {
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	first, _ := consoleChoice(t, s, c, h)
	runDesignJS(t, designQueuePage(t, h)+`
 id=`+strconv.FormatInt(first.Chat, 10)+`;location.pathname='/design/'+id;await draw();
 assert.equal(input().disabled,true);const source=`+strconv.FormatInt(first.Turn, 10)+`;
 assert.ok(root.querySelector('[data-choice="'+source+'"]'));assert.ok(root.querySelector('[data-choice-text]'));
 console.log('new page loads durable pending card after reload',process.version,process.platform,process.arch);
 `)
}
