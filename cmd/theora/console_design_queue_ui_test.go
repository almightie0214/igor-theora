package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Run the embedded module with a connected DOM and the real HTTP/store API.
// The only transport fault drops a successful POST response, not the write.
func designQueueScript(t *testing.T) string {
	_, _, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	return designQueuePage(t, h)
}

func designQueuePage(t *testing.T, h http.Handler) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "localhost:1234"; h.ServeHTTP(w, r) }))
	t.Cleanup(server.Close)
	d := mustConsoleAsset(t, "design.js")
	d = strings.Replace(d, "import * as V from '/static/views.js';", "const V={icons:{panel:'panel',clip:'clip',send:'send',square:'square',zap:'zap',x:'x',down:'down'},esc:s=>String(s??''),md:s=>String(s),empty:s=>s,relative:()=>'',timeTag:()=>'',stamp:s=>s};", 1)
	return designStreamDOM + d + `
 const base=` + strconv.Quote(server.URL) + `;
 const network=globalThis.fetch;
 globalThis.fetch=(path,options)=>network(new URL(path,base),options);
 let posts=[],statuses=[],drop=false,reject=false,rejectText=false,reloads=0,api,id=0,beforeReload=null,onPost=null,detailFault=false;
 const tick=()=>new Promise(resolve=>setImmediate(resolve));
 const get=async(path,format='json')=>{if(detailFault&&/^\/api\/design\/\d+$/.test(path))throw Error('detail unavailable');const r=await fetch(path);assert.equal(r.status,200,path);return r[format]();};
 const post=async(path,payload)=>{
  posts.push({path,payload:structuredClone(payload)});
  if(reject){const status=reject===true?409:reject;reject=false;return {status,error:'version conflict'};}
  if(rejectText){payload={...payload,text:'x'.repeat(32769)};rejectText=false;}
  const r=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json','Origin':'http://localhost:1234'},body:JSON.stringify(payload)});
  const body=await r.json();statuses.push(r.status);
  if(drop){drop=false;assert.equal(r.status,200);throw Error('response lost');}
  if(onPost)onPost(body);
  return {...body,status:r.status};
 };
 const draw=()=>api.draw(root,id,'running',()=>true);
 const open=()=>{api=create(get,post,async(path,first)=>{if(first?.current())first.adopt();id=Number(path.split('/').at(-1));location.pathname=path;await draw();},()=>{},async()=>{reloads++;if(beforeReload)beforeReload();await draw();},(node,run)=>Math.max(0,...run.events.map(e=>e.seq)));};
 const input=()=>document.getElementById('design-text');
 const setText=value=>{input().value=value;input().fire('input');input().oninput();};
 const send=()=>document.getElementById('design-send').onclick();
 const action=(turn,kind)=>root.querySelectorAll('[data-queue-action]').find(b=>Number(b.dataset.turn)===turn&&b.dataset.queueAction===kind).onclick();
 const label=turn=>root.querySelector('[data-delivery="'+turn+'"]').textContent;
 const attach=async(name='note.txt')=>{document.getElementById('design-file-input').onchange({target:{files:[{name,type:'text/plain',size:3,arrayBuffer:async()=>new Uint8Array([97,98,99]).buffer}],value:'x'}});await tick();await tick();};
 open();location.pathname='/design';await draw();
 `
}

func TestConsoleDesignQueueView(t *testing.T) {
	runDesignJS(t, designQueueScript(t)+`
 setText('first');await attach();drop=true;await send();
 assert.equal(input().value,'first');assert.equal(document.getElementById('design-files').children.length,1);
 assert.equal(id,0,'lost first response must not change chat 0');
 const original=structuredClone(posts.at(-1));assert.ok(original.payload.request_id);
 // Retrying must use the original intent even if the composer changes meanwhile.
 setText('next draft');await send();assert.deepEqual(posts.at(-1),original);
 assert.equal(input().value,'next draft','only consumed text is cleared');assert.ok(id>0);
 let snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.length,1);
 setText('queue me');await attach('queued.txt');beforeReload=()=>{assert.ok(root.querySelectorAll('[data-message]').some(n=>n.textContent.includes('queue me')),'POST input must be visible before detail reload');assert.ok(root.querySelectorAll('[data-delivery]').some(n=>n.textContent.includes('대기열')));};await send();beforeReload=null;
 snapshot=await get('/api/design/'+id);const q=snapshot.turns.at(-1).id;
 assert.equal(snapshot.turns.at(-1).delivery,'queued');assert.match(label(q),/대기열/);
 assert.match(root.querySelector('[data-message="'+q+':user"]').textContent,/queue me/);
 await action(q,'edit');assert.equal(input().value,'queue me');assert.equal(document.getElementById('design-files').children.length,1);
 setText('edited');reject=true;await send();assert.equal(input().value,'edited');
 assert.equal(document.getElementById('design-files').children.length,1,'409 keeps attachments');
 assert.match(document.getElementById('design-error').textContent,/version conflict/);
 await send();snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.at(-1).text,'edited');assert.equal(snapshot.turns.at(-1).edit_version,1);
 assert.equal(snapshot.turns.at(-1).attachments[0].name,'queued.txt');
 assert.equal(posts.at(-1).payload.edit_version,0,'retry keeps original CAS version');
 await action(q,'now');assert.equal(posts.at(-1).payload.edit_version,1,'promotion uses confirmed server version');
 snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.at(-1).id,q);assert.equal(snapshot.turns.at(-1).delivery,'ready');assert.match(label(q),/수용됨/);
 setText('cancel me');await send();snapshot=await get('/api/design/'+id);const cancel=snapshot.turns.at(-1).id;
 await action(cancel,'cancel');snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.at(-1).delivery,'cancelled');assert.match(label(cancel),/취소됨/);
 // A new UI instance reads pending state, IDs and versions from the server.
 root.replaceChildren();open();await draw();assert.match(label(q),/수용됨/);assert.match(label(cancel),/취소됨/);
 setText('keep after stop');await send();snapshot=await get('/api/design/'+id);const keep=snapshot.turns.at(-1).id;
 await document.getElementById('design-stop').onclick();snapshot=await get('/api/design/'+id);
 assert.equal(snapshot.chat.queue_paused,true);assert.equal(snapshot.turns.at(-1).delivery,'queued');assert.match(label(keep),/자동 전송 정지/);
 root.replaceChildren();open();await draw();assert.match(label(keep),/자동 전송 정지/);
 await action(keep,'now');snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.queue_paused,false);assert.equal(snapshot.turns.at(-1).id,keep);assert.equal(snapshot.turns.at(-1).delivery,'ready');
 setText('unknown server result');await attach('uncertain.txt');reject=503;await send();const uncertain=posts.at(-1).payload;assert.equal(input().value,'unknown server result');assert.match(root.querySelector('#design-files').textContent,/uncertain.txt/);
 setText('new draft after 503');reject=false;await send();assert.deepEqual(posts.at(-1).payload,uncertain);assert.equal(input().value,'new draft after 503');
 console.log('queue HTTP/store: lost first response + immutable request retry, immediate transcript, attachment edit, 409 retention, CAS version, promotion/cancel, Stop pause/reload/explicit restart, 503 snapshot retry OK',process.version,process.platform,process.arch);
 `)
}

func TestConsoleDesignStopRunningView(t *testing.T) {
	for _, control := range []string{"design-stop", "design-send"} {
		t.Run(control, func(t *testing.T) {
			_, s, c, h := writeConsole(t)
			c.wakeSettings = func(string) {}
			first := postDesignInput(t, h, "/design/send", map[string]any{"text": "older ready", "request_id": "ready"}, 200)
			steer := postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "higher priority", "mode": "steer", "request_id": "steer"}, 200)
			queued := postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "keep queued", "mode": "queue", "request_id": "queued"}, 200)
			ctx := context.Background()
			run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: c.now()})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.ClaimDesignQueue(ctx, first.Chat, steer.Turn, 0, run, c.now()); err != nil {
				t.Fatal(err)
			}
			runDesignJS(t, designQueuePage(t, h)+`
  id=`+strconv.FormatInt(first.Chat, 10)+`;location.pathname='/design/'+id;await draw();
  const active=`+strconv.FormatInt(steer.Turn, 10)+`,waiting=`+strconv.FormatInt(queued.Turn, 10)+`,run=`+strconv.FormatInt(run, 10)+`;
  let snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.current_run,run);
  assert.equal(snapshot.turns[0].delivery,'ready');assert.ok(snapshot.turns[0].id<active);assert.equal(snapshot.turns[1].delivery,'running');assert.equal(snapshot.turns[1].run_id,run);
  await document.getElementById(`+strconv.Quote(control)+`).onclick();assert.deepEqual(posts.at(-1),{path:'/design/stop',payload:{chat:id,turn:active}});
  snapshot=await get('/api/design/'+id);assert.equal(snapshot.chat.queue_paused,true);
  assert.equal(snapshot.turns[0].error,'');assert.equal(snapshot.turns[0].delivery,'ready','Stop must preserve the lower-id waiting input');
  assert.ok(snapshot.turns[1].error);assert.equal(snapshot.turns[1].id,active);assert.equal(snapshot.turns[2].id,waiting);assert.equal(snapshot.turns[2].delivery,'queued');assert.equal(snapshot.turns[2].error,'');
  console.log('Stop real HTTP/store: lower ready id preserved, higher running id stopped, queue paused and preserved; control='+`+strconv.Quote(control)+`,process.version,process.platform,process.arch);
  `)
			if err := s.FinishRun(ctx, run, "interrupted", graph.Interrupted, "", store.Usage{}, c.now()); err != nil {
				t.Fatal(err)
			}
			runDesignJS(t, designQueuePage(t, h)+`
  id=`+strconv.FormatInt(first.Chat, 10)+`;location.pathname='/design/'+id;await draw();
  const before=await get('/api/design/'+id);assert.equal(before.chat.current_run,0);assert.equal(before.chat.queue_paused,true);assert.equal(before.turns[0].delivery,'ready');assert.equal(before.turns[2].delivery,'queued');
  // The initial timing button keeps queue as its default.
  document.getElementById('design-queue-mode').onclick();
  setText('explicit restart');await send();assert.equal(statuses.at(-1),200);assert.equal(posts.at(-1).payload.mode,'steer','paused explicit send must outrank the older ready input');
  const after=await get('/api/design/'+id);assert.equal(after.chat.queue_paused,false);assert.equal(after.turns.length,before.turns.length+1);assert.equal(after.turns.at(-1).text,'explicit restart');assert.equal(after.turns.at(-1).delivery,'steer');
  assert.deepEqual(after.turns.slice(0,-1),before.turns,'restart must preserve every existing ready/stopped/queued input');assert.equal(input().value,'');
  console.log('after run cleanup: default send clears pause, outranks older ready, and preserves existing inputs',process.version,process.platform,process.arch);
  `)
			next, err := s.PendingDesignTurn(ctx)
			if err != nil || next == nil {
				t.Fatal(next, err)
			}
			_, rows, err := s.DesignChat(ctx, first.Chat)
			if err != nil {
				t.Fatal(err)
			}
			if next.ID != rows[len(rows)-1].ID || next.Text != "explicit restart" {
				t.Fatal("restart is not the next dispatch candidate", next)
			}
			nextRun, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: c.now()})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.ClaimDesignQueue(ctx, first.Chat, next.ID, 0, nextRun, c.now()); err != nil {
				t.Fatal("restart must be executable", err)
			}
		})
	}
}

func TestConsoleDesignQueueAfterRejectedView(t *testing.T) {
	for _, status := range []int{400, 409} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			runDesignJS(t, designQueueScript(t)+`
  const expected=`+strconv.Itoa(status)+`;
  setText('first');await send();const usedID=posts[0].payload.request_id;
  setText('queue target');await send();const snapshot=await get('/api/design/'+id),q=snapshot.turns.at(-1).id;
  setText('rejected new input');await attach('draft.txt');
  const uuid=crypto.randomUUID;if(expected===409)crypto.randomUUID=()=>usedID;else rejectText=true;
  await send();crypto.randomUUID=uuid;assert.equal(posts.at(-1).path,'/design/send');assert.equal(statuses.at(-1),expected,'must receive a real HTTP rejection');
  assert.equal(input().value,'rejected new input');assert.equal(document.getElementById('design-files').children.length,1);
  await action(q,'edit');assert.equal(input().value,'rejected new input','nonempty draft still blocks queue edit');
  setText('');await action(q,'edit');assert.equal(input().value,'','attachment alone still blocks queue edit');assert.equal(document.getElementById('design-files').children.length,1);
  document.getElementById('design-files').querySelector('[data-remove-file]').onclick();assert.equal(document.getElementById('design-files').children.length,0);assert.doesNotMatch(document.getElementById('design-delivery-note').textContent,/재시도/);assert.equal(document.getElementById('design-send').getAttribute('aria-label'),'생성 정지');
  const sentCount=posts.length;await action(q,'edit');assert.equal(posts.length,sentCount);assert.equal(input().value,'queue target','cleared confirmed rejection must allow queue edit');assert.equal(document.getElementById('design-edit-cancel').hidden,false);
  setText('edited after rejection');await send();assert.equal(posts.at(-1).path,'/design/queue/edit');assert.equal(statuses.at(-1),200);
  assert.equal((await get('/api/design/'+id)).turns.find(t=>t.id===q).text,'edited after rejection');
  // Unlike confirmed rejection, a lost response remains protected even when emptied.
  document.getElementById('design-queue-mode').onclick();setText('uncertain input');await attach('unknown.txt');drop=true;await send();const original=structuredClone(posts.at(-1));
  setText('');document.getElementById('design-files').querySelector('[data-remove-file]').onclick();await action(q,'edit');assert.equal(input().value,'');assert.match(document.getElementById('design-error').textContent,/먼저/);assert.equal(document.getElementById('design-edit-cancel').hidden,true);
  await send();assert.deepEqual(posts.at(-1),original,'unconfirmed input must retain the original retry');
  console.log('queue edit after actual '+expected+': nonempty draft/attachments protected, cleared rejection abandoned, queue edit succeeds, unknown response still protected',process.version,process.platform,process.arch);
  `)
		})
	}
}

func TestConsoleDesignSteerSendView(t *testing.T) {
	script := strings.TrimSuffix(designStreamScript(t), "\n{")
	script = strings.Replace(script, "return {status:200};", `if(path==='/design/send'){
 const input={id:71,text:payload.text,delivery:'steer',edit_version:0,model:payload.model};detail.turns.push(input);return {status:200,chat:7,turn:71,input};}return {status:200};`, 1)
	runDesignJS(t, script+`
 await draw();const input=document.getElementById('design-text');
  const timing=document.getElementById('design-timing'),queue=document.getElementById('design-queue-mode'),steer=document.getElementById('design-steer-mode');
  assert.equal(timing.hidden,false);assert.equal(queue.getAttribute('aria-pressed'),'true');assert.equal(steer.getAttribute('aria-pressed'),'false');
 steer.onclick();assert.equal(steer.getAttribute('aria-pressed'),'true');assert.equal(queue.getAttribute('aria-pressed'),'false');assert.match(document.getElementById('design-delivery-note').textContent,/현재 단계가 끝나면 반영/);
 const readingThread=document.getElementById('design-thread');readingThread.scrollTop=80;readingThread.fire('scroll');const readingAnchor=root.querySelector('[data-message="1:user"]'),anchorTop=readingAnchor.getBoundingClientRect().top;
 input.value='새 방향';input.fire('input');input.oninput();
 input.fire('compositionstart');await document.getElementById('design-send').onclick();assert.equal(posts.length,0,'IME click must not send');input.fire('compositionend');
 input.onkeydown({key:'Enter',shiftKey:true,preventDefault(){throw Error('newline submitted');}});assert.equal(posts.length,0);
 input.onkeydown({key:'Enter',preventDefault(){throw Error('Enter must insert newline');}});assert.equal(posts.length,0);
  input.fire('compositionstart');input.onkeydown({key:'Enter',ctrlKey:true,preventDefault(){throw Error('IME submitted');}});assert.equal(posts.length,0);input.fire('compositionend');
  input.onkeydown({key:'Enter',ctrlKey:true,preventDefault(){}});await tick();
 assert.equal(posts.length,1);assert.equal(posts[0].path,'/design/send');assert.equal(posts[0].payload.mode,'steer');assert.ok(posts[0].payload.request_id);
 assert.equal(readingThread.scrollTop,80);assert.equal(root.querySelector('[data-message="1:user"]').getBoundingClientRect().top,anchorTop,'send does not force bottom');
 assert.equal(input.value,'');assert.match(root.querySelector('[data-delivery="71"]').textContent,/반영 대기/);assert.doesNotMatch(root.querySelector('[data-delivery="71"]').textContent,/반영됨/);
 queue.onclick();assert.equal(posts[0].payload.mode,'steer','next timing never changes the accepted input');
 console.log('steer controls: connected exclusive buttons, honest safe-boundary description, IME/Enter newline guard, Ctrl+Enter send, request id and accepted-not-applied state OK',process.version,process.platform,process.arch);
 `)
}

func TestConsoleDesignQueueVersionView(t *testing.T) {
	runDesignJS(t, designQueueScript(t)+`
 setText('first');await send();setText('queued');await send();
 let snapshot=await get('/api/design/'+id);const q=snapshot.turns.at(-1).id;
 await action(q,'edit');setText('my edit');await attach();
 // Another tab edits the same version. This is a real store conflict.
 let result=await post('/design/queue/edit',{chat:id,turn:q,edit_version:0,text:'other tab'});assert.equal(result.status,200);
 await send();assert.equal(input().value,'my edit');assert.equal(document.getElementById('design-files').children.length,1);
 assert.equal(posts.at(-1).payload.edit_version,0);
 snapshot=await get('/api/design/'+id);assert.equal(snapshot.turns.at(-1).text,'other tab');assert.equal(snapshot.turns.at(-1).edit_version,1);
 await draw();assert.equal(input().value,'my edit','server redraw cannot replace a conflicting draft');
 assert.match(root.querySelector('[data-message="'+q+':user"]').textContent,/other tab/);
 console.log('queue real stale CAS: 409 retains local text and attachment while authoritative transcript updates OK',process.version,process.platform,process.arch);
 `)
}

// Use actual request-detail formatting for both full and compact log payloads.
func designRequestDetails(t *testing.T) string {
	checkpoint := codex.Request{Model: "actual", Items: []codex.Item{{Kind: "message", Role: "user", Text: "# 요약할 기록\n요약할 자료"}}}
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	full := consoleRow{"kind": "model_request", "text": consoleRequestDetail(string(raw))}
	item, err := json.Marshal(checkpoint.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	compact := consoleRow{"kind": "model_request", "text": consoleRequestDetail(`{"Model":"actual","Keep":0,"Append":[{"item":` + string(item) + `}]}`)}
	main := consoleRow{"kind": "model_request", "text": consoleRequestDetail(`{"Model":"actual","Keep":2,"Append":[]}`)}
	body, err := json.Marshal(map[string]any{"1": full, "2": compact, "3": main, "4": main})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestConsoleDesignSteerView(t *testing.T) {
	_, s, c, h := writeConsole(t)
	c.wakeSettings = func(string) {}
	first := postDesignInput(t, h, "/design/send", map[string]any{"text": "active", "request_id": "active"}, 200)
	queued := postDesignInput(t, h, "/design/send", map[string]any{"chat": first.Chat, "text": "queued", "request_id": "queued", "mode": "queue"}, 200)
	ctx := context.Background()
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: c.now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDesignTurnRun(ctx, first.Turn, run); err != nil {
		t.Fatal(err)
	}
	snapshot := designRead(t, h, "/api/design/"+strconv.FormatInt(first.Chat, 10))
	body, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	script := strings.TrimSuffix(designStreamScript(t), "\n{")
	script = strings.Replace(script, "if(path.startsWith('/api/log/'))return [];", "if(path.includes('?event='))return requestBodies[path.split('=').at(-1)];if(path.startsWith('/api/log/'))return logs;", 1)
	script = strings.Replace(script, "return {status:200};", "if(path==='/design/stop'){detail.chat.queue_paused=true;detail.chat.pending=false;detail.turns[0].delivery='done';detail.turns[0].error='stopped';}return {status:200};", 1)
	runDesignJS(t, script+`
 const requestBodies=`+designRequestDetails(t)+`;let logs=[];detail=`+string(body)+`;location.pathname='/design/'+detail.chat.id;
 const active=detail.turns[0],q=detail.turns[1];active.delivery='running';
 const view=()=>api.draw(root,detail.chat.id,'running',()=>true);
 const label=id=>root.querySelector('[data-delivery="'+id+'"]').textContent;
 await view();await api.refreshLogs();await tick();assert.match(label(active.id),/반영 중/);assert.doesNotMatch(label(active.id),/반영됨/);
 // Checkpoint/compaction and tools cannot establish application.
 logs=[{id:active.run_id,open:true,events:[{seq:1,kind:'model_request'}]}];await view();await api.refreshLogs();await tick();assert.doesNotMatch(label(active.id),/반영됨/,'failed checkpoint without note is not main');
 logs=[{id:active.run_id,open:true,events:[{seq:2,kind:'model_request'}]}];await view();await api.refreshLogs();await tick();assert.doesNotMatch(label(active.id),/반영됨/);
 logs=[{id:active.run_id,open:true,events:[{seq:3,kind:'model_request'}]}];await view();await api.refreshLogs();await tick();assert.match(label(active.id),/반영됨/);
 const input=document.getElementById('design-text');input.value='unsent draft';input.fire('input');input.oninput();input.focus();input.selectionStart=2;input.selectionEnd=4;
 await root.querySelectorAll('[data-queue-action]').find(b=>b.dataset.queueAction==='edit').onclick();
 assert.equal(input.value,'unsent draft');assert.equal(document.activeElement,input);assert.equal(input.selectionStart,2);assert.match(document.getElementById('design-error').textContent,/먼저/);
 await document.getElementById('design-stop').onclick();await tick();await view();
 assert.equal(posts.at(-1).path,'/design/stop');assert.equal(posts.at(-1).payload.turn,active.id);
 assert.equal(input.value,'unsent draft');assert.equal(detail.turns[1].id,q.id);assert.equal(detail.turns[1].delivery,'queued');assert.match(label(q.id),/자동 전송 정지/);
 // A steer claim is not application until the new run's first main request.
 active.delivery='steered';active.error='';active.answer='추가 지시를 반영해 이어서 진행합니다.';
 q.delivery='steer';await view();assert.match(label(q.id),/반영 대기/);
 q.delivery='running';q.run_id=999;logs=[];await view();await api.refreshLogs();await tick();assert.doesNotMatch(label(q.id),/반영됨/);
 logs=[{id:999,open:true,events:[{seq:4,kind:'model_request'}]}];await view();await api.refreshLogs();await tick();assert.match(label(q.id),/반영됨/);
 q.run_id=1000;logs=[];await view();await api.refreshLogs();await tick();assert.doesNotMatch(label(q.id),/반영됨/,'new run cannot inherit old application');
 console.log('steer view: claim vs actual main request, compaction exclusion, per-run reset, Stop queue pause/preservation, draft/focus/selection edit guard OK',process.version,process.platform,process.arch);
 `)
	if queued.Turn <= first.Turn {
		t.Fatal("queue fixture order")
	}
}

func TestConsoleDesignComposerBehavior(t *testing.T) {
	runDesignJS(t, designQueueScript(t)+`
 const node=id=>document.getElementById('design-'+id),button=node('send');
 assert.equal(node('text').getAttribute('aria-label'),'메시지 (32 KiB)');
 assert.equal(node('attach').getAttribute('aria-label'),'파일 첨부');
 assert.equal(node('model').getAttribute('aria-haspopup'),'listbox');
 assert.equal(node('model-search').getAttribute('role'),'combobox');
 assert.equal(node('model-list').getAttribute('role'),'listbox');
 assert.equal(node('model-search').getAttribute('aria-controls'),node('model-list').id);
 assert.equal(node('fast').getAttribute('aria-describedby'),'design-fast-note');assert.ok(node('fast-note'));
 for(const value of ['', '  \n\t']){setText(value);assert.equal(button.hidden,true);await send();assert.equal(posts.length,0);}
 setText('가'.repeat(10923));await send();assert.equal(posts.length,0);assert.match(node('error').textContent,/32 KiB/);
 setText(' ');await attach('only.txt');assert.equal(button.hidden,false);reject=true;await send();
 assert.equal(posts.at(-1).payload.text,' ');assert.equal(posts.at(-1).payload.attachments[0].name,'only.txt');
 assert.equal(input().value,' ');assert.equal(node('files').children.length,1);
 node('files').querySelector('[data-remove-file]').onclick();assert.equal(button.hidden,true);
 const select=async file=>{node('file-input').onchange({target:{files:[file],value:''}});await tick();await tick();};
 let finish;const bytes=new Promise(resolve=>finish=resolve);
 await select({name:'wait.txt',type:'text/plain',size:1,arrayBuffer:()=>bytes});
 const postCount=posts.length,waiting=send();await tick();assert.equal(button.disabled,true);assert.equal(posts.length,postCount);
 finish(new Uint8Array([97]).buffer);reject=true;await waiting;assert.equal(posts.length,postCount+1);assert.equal(posts.at(-1).payload.attachments[0].name,'wait.txt');
 node('files').querySelector('[data-remove-file]').onclick();
 for(let i=0;i<5;i++)await attach('note'+i+'.txt');await attach('sixth.txt');assert.equal(node('files').children.length,5);assert.match(node('error').textContent,/5개/);
 while(node('files').children.length)node('files').querySelector('[data-remove-file]').onclick();
 const textFile=n=>({name:'large.txt',type:'text/plain',size:n,arrayBuffer:async()=>new Uint8Array(n).fill(97).buffer});
 await select(textFile(256*1024+1));assert.equal(node('files').children.length,0);assert.match(node('error').textContent,/256 KiB/);
 await select(textFile(128*1024));await select(textFile(128*1024+1));assert.equal(node('files').children.length,1);assert.match(node('error').textContent,/256 KiB/);
 console.log('PASS composer DOM ARIA, empty/byte limit, attachment-only/refusal, delayed files, five/text aggregate limits');
 `)
}

func TestConsoleDesignAcceptedReadFailure(t *testing.T) {
	runDesignJS(t, designQueueScript(t)+`
 setText('first accepted');onPost=()=>{setText('newer input');detailFault=true;};await send();onPost=null;
 const confirmed=id;assert.ok(confirmed>0);assert.equal(location.pathname,'/design/'+confirmed);
 assert.equal(input().value,'newer input');assert.equal(document.getElementById('design-send').disabled,true);
 assert.match(document.getElementById('design-error').textContent,/수용됨/);
 await send();assert.equal(posts.length,1,'accepted request must not be posted again');
 detailFault=false;await draw();assert.equal(id,confirmed);assert.equal(input().value,'newer input');assert.equal(document.getElementById('design-send').disabled,false);
 assert.equal((await get('/api/design/'+confirmed)).turns.length,1);assert.equal(posts.length,1);
 console.log('PASS accepted first id/new input retained through failed GET; normal refresh releases acceptance without another POST');
 `)
}
