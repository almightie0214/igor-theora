import assert from 'node:assert/strict';
process.argv[2]='rows';
const F=await import('./console_dom_fixture.mjs');
const {run,flush,move,$,document,requests,rows,projects,baseFor:fixtureBase,timers,apiOverrides}=F;
let providerRows=[{id:'codex',name:'Codex',login:true,key:false,connected:true},{id:'claude',name:'Claude',login:true,key:true,connected:true},{id:'xai',name:'xAI',login:true,key:false,connected:true},{id:'coral',name:'Coral',login:false,key:true,connected:true}];
const baseFor=id=>{const base=fixtureBase(id);if(id==='A')base.snapshot.providers=providerRows;return base;};
const frame=(type,data)=>run(`events.handlers.${type}({data:${JSON.stringify(JSON.stringify(data))}})`);
const tables=(names,project='A')=>frame('tables',{project,tables:names});
const delta=(project,tasks,extra={})=>frame('rows',{source:project,tasks,...extra});
await flush();
assert.ok($('board'));
assert.ok(!requests.some(p=>p.startsWith('/api/snapshot')||p.startsWith('/api/project-board')||p.startsWith('/api/project-search')),'empty query base must be the board read');
const before=requests.length;
const untouched=document.querySelector('tr[data-task="B/g/t"]');
await delta('A',[{...rows[0],title:'Pushed Alpha',status:'running'}],{counts:{ready:0,blocked:0,running:1,pending:0,done:1}});await flush();
assert.equal(requests.length,before);assert.match($('content').textContent,/Pushed Alpha/);
assert.equal(document.querySelector('[data-count="running"] strong').textContent,'1');
assert.equal(document.querySelector('tr[data-task="B/g/t"]'),untouched);
await delta('B',[{...rows[1],title:'Pushed Beta'}]);await flush();
assert.equal(requests.length,before);assert.match($('content').textContent,/Pushed Beta/);
console.log('PASS base/rows: no board GET, one row and counts, untouched DOM and external source isolation');

{
 const body='{"private":"sse-body-secret';
 let original;try{run('JSON.parse('+JSON.stringify(body)+')');}catch(error){original=error.message;}
 const clearErrors=()=>run('for(const node of [...$("toasts").children])removeToast(node);clearAreaError();');
 const snapshot=run('JSON.stringify([...sourceViews])'),before=requests.length;
 for(const name of ['base','rows','log','tables']) {
  clearErrors();
  const stream=name==='tables'?'projectStreams.get("B")':'events';
  await run(stream+'.handlers.'+name+'({data:'+JSON.stringify(body)+'})');await flush();
  const notices=$('toasts').children;assert.equal(notices.length,1);
  const message=notices[0].dataset.message;
  assert.ok(message.includes(original));assert.ok(message.includes('SSE /events '+name));
  assert.ok($('area-error').textContent.includes(message));
  assert.doesNotMatch(message,/sse-body-secret|project=|fixture.invalid/);
  assert.equal(run('JSON.stringify([...sourceViews])'),snapshot,'a bad frame must not apply partial data');
 }
 clearErrors();
 run(`{const parse=JSON.parse;
  JSON.parse=text=>{try{return parse(text);}catch(error){error.message='JSON Parse error: Unexpected identifier "sse-quoted-body"';throw error;}};
  try{events.handlers.rows({data:'sse-quoted-body'});}finally{JSON.parse=parse;}
 }`);await flush();
 const quoted=$('toasts').children[0].dataset.message;
 assert.match(quoted,/SSE \/events rows.*SyntaxError/);assert.doesNotMatch(quoted,/sse-quoted-body|Unexpected identifier/);
 assert.ok($('area-error').textContent.includes(quoted));
 assert.equal(requests.length,before,'a bad frame must not trigger a GET or retry');
 for(const [name,data] of [['rows',{source:'A',tasks:{}}],['base',{sources:null}]]) {
  clearErrors();await frame(name,data);await flush();
  assert.equal($('toasts').children.length,1);
  const message=$('toasts').children[0].dataset.message;
  assert.ok(message.length>0);assert.doesNotMatch(message,/JSON ·|SSE \/events/,'valid JSON apply failures are not JSON read failures');
  assert.ok($('area-error').textContent.includes(message));
 }
 clearErrors();
 await delta('A',[{...rows[0],title:'After bad frame'}]);await flush();
 assert.match($('content').textContent,/After bad frame/);assert.equal($('toasts').children.length,0);
 console.log('PASS SSE JSON: safe original diagnostic and /events base/rows/log/tables in toast/area, parser body quotes and external query/body omitted with error type retained, no apply/read/retry; sync and async apply failures remain unlabelled, next valid frame applies');
}

await run('openTask("A/g/t")');await flush();
const log={project:'A',goal:'g',task:'t',runs:[{run:12,header:'run 12 g/t/a1/implement-r1 [running]',open:true,events:[{seq:7,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'push log line'}]}],after:99};
let n=requests.length;await frame('log',log);await flush();
assert.equal(requests.length,n);assert.match($('detail-log').textContent,/push log line/);assert.equal(run('state.after'),7,'cursor must follow this Task, not global after');
await frame('log',log);await frame('log',{...log,project:'B'});assert.equal($('detail-log').querySelectorAll('.event').length,1,'duplicate or foreign log frame was appended');
const next=baseFor('A');next.snapshot.tasks[0].title='Reconnected Alpha';
n=requests.length;await frame('base',{sources:[next]});await flush();
assert.match($('content').textContent,/Reconnected Alpha/);
assert.equal(requests.slice(n).filter(p=>p.startsWith('/api/log/')).length,1);assert.ok(requests.slice(n).some(p=>p.includes('&after=7')));
assert.ok(!requests.slice(n).some(p=>p.startsWith('/api/project-board')||p.startsWith('/api/snapshot')));
$('raw').onclick();await flush();n=requests.length;
await frame('log',log);await flush();assert.deepEqual(requests.slice(n),['/log/g/t?project=A']);assert.equal($('detail-log').textContent,'raw A');
console.log('PASS log: append without GET; source isolation; base reads once after the Task cursor; raw remains separate');
{
 $('raw').onclick();await flush();
 const box=$('detail-log'),notice=()=>$('log-pane').querySelector('.log-new');
 const runs=seqs=>[{run:20,header:'run 20 g/t/a1/implement-r1 [running]',open:true,events:seqs.map(i=>({seq:i,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'line '+i}))}];
 box.scrollTop=700;box.scrollHeight=800;box.clientHeight=100;
 await frame('log',{project:'A',goal:'g',task:'t',runs:runs([0,1,2,3,4,5,6,7,8,9])});await flush();
 assert.equal(box.scrollTop,800,'the bottom did not follow the first lines');
 box.scrollTop=0;box.scrollHeight=1600;
 await frame('log',{project:'A',goal:'g',task:'t',runs:runs([10,11,12,13,14,15,16,17,18,19])});await flush();
 assert.equal(box.scrollTop,0,'a new matching line stole the reading position');
 assert.equal(notice()?.getAttribute('aria-label'),'새 로그 10개','the reading position lost its new-log notice');
 assert.equal(box.querySelectorAll('.event').length,20,'the new lines did not arrive');
 box.scrollTop=box.scrollHeight-box.clientHeight;
 await frame('log',{project:'A',goal:'g',task:'t',runs:runs([20])});await flush();
 assert.equal(box.scrollTop,box.scrollHeight,'a reader at the bottom did not follow the newest line');
 assert.equal([...box.querySelectorAll('.event')].at(-1).textContent.includes('line 20'),true);
 console.log('PASS log place: an earlier reading position is kept with its 새 로그 n개 notice while a bottom reader follows the newest line');
}
{
 const box=$('detail-log');
 const long={run:30,header:'run 30 g/t/a1/implement-r1 [running]',open:true,model:'provider/'+'m'.repeat(80),events:[{seq:300,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'wrapped heading',more:true}]};
 await frame('log',{project:'A',goal:'g',task:'t',runs:[long]});await flush();
 const section=$('log-run-30');assert.ok(section,'the long run did not arrive');
 assert.match(section.querySelector('.run-model').textContent,/m{80}/,'the heading dropped its long model');
 const line=section.querySelector('.event');
 assert.equal(line.getAttribute('aria-expanded'),'false');
 line.click();await flush();
 assert.equal(line.getAttribute('aria-expanded'),'true','the row under a long heading did not open');
 assert.ok(line.querySelector('.event-detail'),'the opened row has no body');
 box.scrollTop=0;box.scrollHeight=2000;
 await frame('log',{project:'A',goal:'g',task:'t',runs:[{...long,events:[{seq:301,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'newer line'}]}]});await flush();
 assert.equal(box.scrollTop,0,'a push over a long heading moved a reader away from the earlier lines');
 assert.equal(line.getAttribute('aria-expanded'),'true','the push closed the open row');
 console.log('PASS long heading: the whole model name and its open row body survive a push, and the reading position holds');
}
{
 const drawn=$('detail-log').querySelector('.run-heading');
 assert.ok(drawn);assert.equal(typeof drawn.resize,'function','the drawn heading is not measured');
 await run('openTask("B/g/t")');await flush();
 await frame('log',{project:'B',goal:'g',task:'t',runs:[{run:40,header:'run 40 g/t/a1/implement-r1 [running]',open:true,events:[{seq:400,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'second task line'}]}]});await flush();
 assert.equal(drawn.isConnected,false);
 assert.equal(drawn.resize,undefined,'a replaced log kept its old heading under observation');
 const current=$('detail-log').querySelector('.run-heading');
 assert.ok(current);assert.equal(typeof current.resize,'function','the current log heading is not measured');
 $('raw').onclick();await flush();
 assert.equal(current.isConnected,false);
 assert.equal(current.resize,undefined,'the raw switch kept the previous log headings under observation');
 $('raw').onclick();await flush();
 await run('closeTaskDetail()');await flush();
 console.log('PASS heading observation: a replaced or closed log releases its headings while the current log keeps measuring them');
}

{
 const searches=()=>requests.filter(path=>path.startsWith('/api/project-search'));
 const reply=(q,ids=['A'])=>({q,matches:ids.map(project=>{const {spec,touches,...row}=rows.find(t=>t.project===project);return {...row};}),goals:F.goals.filter(g=>ids.includes(g.project)).map(({summary,tasks,...g})=>g),projects,partial:false,registry_error:''});
 const input=async q=>{$('search').value=q;$('search').oninput();await flush();};
 const key='/api/project-search';
 await move('/tasks');
 apiOverrides.set(key,reply('remote-only'));await input('remote-only');
 assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['A/g/t']);
 const original=JSON.parse(run('JSON.stringify(sourceViews.get("A"))'));
 assert.ok([...original.tasks,...original.graph_tasks].every(row=>!Object.hasOwn(row,'search_match')),'search annotation changed the source snapshot');
 let reads=searches().length;
 await frame('base',{sources:[baseFor('A')]});await flush();
 assert.ok(searches().length>reads,'reconnect base must reread an unchanged query');
 reads=searches().length;await tables(['events']);await tables(['runs']);await flush();assert.equal(searches().length,reads,'unrelated tables must not search');
 await delta('A',[{...rows[0],title:'Unrelated local text'}]);await flush();
 assert.equal(searches().length,reads+1);assert.ok(document.querySelector('#board tr[data-task="A/g/t"]'),'SSE reapplied a raw text predicate');
 {
  const taskPath='/api/task/g/t?project=A';
  const detail={...rows[0],spec:'Original detail body only',touches:['original/detail.go']};
  apiOverrides.set(taskPath,detail);
  document.querySelector('#board tr[data-task="A/g/t"]').click();await flush();
  document.querySelector('[data-detail-tab="task"]').click();await flush();
  assert.equal(run('state.task.spec'),detail.spec);
  const {spec,touches,...lean}=rows[0];
  const before=requests.length;
  await delta('A',[{...lean,title:'Lean metadata update',attempt:2}]);await flush();
  assert.equal(requests.slice(before).filter(path=>path.startsWith('/api/task/')).length,0,'a lean row must not force a detail GET');
  assert.equal(run('state.task.title'),'Lean metadata update');assert.equal(run('state.task.attempt'),2);
  assert.equal(run('state.task.spec'),detail.spec,'omitted row body must keep the fetched detail body');
  assert.deepEqual(JSON.parse(run('JSON.stringify(state.task.touches)')),detail.touches,'omitted touches must keep fetched paths');
  assert.match($('detail-overview').textContent,/Original detail body only/);
  assert.match($('detail-overview').textContent,/original\/detail.go/);
  const updated={...detail,spec:'Changed detail body only',touches:[]};
  apiOverrides.set(taskPath,updated);apiOverrides.set(key,reply('remote-only',['B']));
  reads=searches().length;const beforeTables=requests.length;
  await tables(['tasks']);await flush();
  assert.equal(searches().length,reads+1,'spec-only tables must search even without rows');
  assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['B/g/t'],'spec-only tables must apply the new search keys');
  assert.equal(requests.slice(beforeTables).filter(path=>path===taskPath).length,1,'spec-only tables must refresh the open detail');
  assert.equal(run('state.task.spec'),updated.spec);assert.deepEqual(JSON.parse(run('JSON.stringify(state.task.touches)')),[],'explicit empty detail paths must replace old paths');
  assert.match($('detail-overview').textContent,/Changed detail body only/);
  assert.doesNotMatch($('detail-overview').textContent,/Original detail body only|original\/detail.go/);
  $('close-detail').onclick();await flush();apiOverrides.delete(taskPath);apiOverrides.set(key,reply('remote-only'));
  await tables(['tasks']);await flush();
  console.log('PASS lean rows: fetched spec/touches survive metadata merge without detail GET; body-only tables refresh current search keys and open detail, including explicit empty paths');
 }
 let release;
 apiOverrides.set(key,new Promise(resolve=>release=resolve));
 const first=tables(['tasks']);await flush();reads=searches().length;
 apiOverrides.set(key,reply('remote-only',['B']));
 const later=tables(['task_edges']);await flush();
 release(reply('remote-only'));await Promise.all([first,later]);await flush();
 assert.equal(searches().length,reads+1,'a change during search needs one later read');
 assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['B/g/t']);
 document.hidden=true;F.dispatch('visibilitychange',{});reads=searches().length;
 assert.equal(run('events'),null,'a hidden tab kept the engine stream');assert.equal(run('projectStreams.size'),0);
 await flush();assert.equal(searches().length,reads,'closing the streams made a search read');
 document.hidden=false;F.dispatch('visibilitychange',{});await flush();
 assert.ok(searches().length>reads,'the reopened base must reread the search');
 reads=searches().length;await run('refresh()');await flush();assert.ok(searches().length>reads,'manual refresh must reread the query');
 apiOverrides.set(key,{...reply('remote-only',[]),partial:true,projects:projects.map(p=>p.id==='B'?{...p,error:'search source offline'}:p)});
 await tables(['tasks']);await flush();
 assert.match($('board-search-status').textContent,/일부 프로젝트 조회 불가.*Beta: search source offline/);assert.doesNotMatch($('content').textContent,/일치하는 Task가 없습니다/);
 apiOverrides.set(key,{...reply('remote-only'),partial:true,projects:projects.map(p=>p.id==='B'?{...p,error:'search source offline'}:p)});
 await tables(['tasks']);await flush();
 assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['A/g/t'],'partial search must keep successfully read matches');
 assert.match($('board-search-status').textContent,/Beta: search source offline/);
 apiOverrides.set(key,reply('remote-only',[]));await tables(['tasks']);await flush();
 assert.match($('content').textContent,/일치하는 Task가 없습니다/);assert.equal($('board-search-status').hidden,true);
 apiOverrides.set(key,reply('remote-only'));await tables(['tasks']);await flush();
 const confirmed=run('boardSearch.at');
 apiOverrides.set(key,Promise.reject(new Error('search failed')));await tables(['tasks']);await flush();
 assert.ok(document.querySelector('#board tr[data-task="A/g/t"]'),'same-query failure discarded earlier rows');
 assert.equal(run('boardSearch.at'),confirmed);assert.match($('board-search-status').textContent,/마지막 확인/);assert.match($('board-search-status').textContent,/search failed/);
 apiOverrides.set(key,Promise.reject(new Error('first search failed')));await input('never-confirmed');
 assert.match($('board-search-status').textContent,/관측 없음.*first search failed/);
 assert.doesNotMatch($('content').textContent,/일치하는 Task가 없습니다/);assert.equal(document.querySelectorAll('#content [data-task]').length,0);
 for(const failure of [false,true]) {
  let resolve,reject;
  apiOverrides.set(key,new Promise((yes,no)=>{resolve=yes;reject=no;}));await input('old-query');
  assert.ok($('content').querySelector('.skeleton'));assert.doesNotMatch($('content').textContent,/일치하는 Task가 없습니다/);
  assert.equal(document.querySelector('[data-count="pending"] strong').textContent,'—','pending search must not claim a confirmed zero');
  const signal=run('[...liveReads.values()].at(-1).controller.signal');
  apiOverrides.set(key,reply('new-query',['B']));await input('new-query');
  assert.equal(signal.aborted,true,'query change must cancel the former GET');
  if(failure)reject(new Error('late search error'));else resolve(reply('old-query'));
  await flush();
  assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['B/g/t']);
  assert.doesNotMatch($('board-search-status').textContent,/late search error/);
 }
 {
  let release;
  apiOverrides.set(key,new Promise(resolve=>release=resolve));await input('membership-query');
  const signal=run('[...liveReads.values()].at(-1).controller.signal');
  projects[1].error='not readable';apiOverrides.set(key,reply('membership-query',['A']));
  await tables(['projects']);await flush();assert.equal(signal.aborted,true,'readable source membership must invalidate the old search');
  release(reply('membership-query',['B']));await flush();
  assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['A/g/t']);
  delete projects[1].error;await tables(['projects']);await flush();
 }
 for(const destination of ['/tasks','/tasks?project=B&q=next-query','/projects','/design']) {
  let release;
  apiOverrides.set(key,new Promise(resolve=>release=resolve));const pending=move('/tasks?q=cancel-query');await flush();
  const signal=run('[...liveReads.values()].at(-1).controller.signal');
  apiOverrides.set(key,reply('next-query',['B']));await move(destination);await flush();
  assert.equal(signal.aborted,true,'clear, source or screen change must cancel the GET');
  release(reply('cancel-query'));await pending;await flush();
  assert.doesNotMatch($('content').textContent,/cancel-query/);
  if(!destination.includes('q='))assert.equal(run('boardSearch'),null);
 }
 {
  apiOverrides.set(key,reply('detail-before'));await move('/tasks?q=detail-before&view=status');
  document.querySelector('#board tr[data-task="A/g/t"]').click();await flush();assert.equal($('detail').hidden,false);
  let release;
  apiOverrides.set(key,new Promise(resolve=>release=resolve));await input('detail-close');
  assert.ok($('content').querySelector('.skeleton'));
  const signal=run('boardSearch.busy.controller.signal'),before=searches().length;
  apiOverrides.set(key,reply('detail-close',['B']));$('close-detail').onclick();await flush();
  assert.equal(signal.aborted,true);assert.equal($('detail').hidden,true);
  assert.equal(searches().length,before+1,'closing detail must replace the unfinished same-query search');
  assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['B/g/t']);
  release(reply('detail-close'));await flush();
  assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['B/g/t'],'late cancelled detail search replaced the new result');
  apiOverrides.set(key,reply('detail-open'));await input('detail-open');
  let reject;
  apiOverrides.set(key,new Promise((_,no)=>reject=no));const pending=tables(['tasks']);await flush();
  const updating=run('boardSearch.busy.controller.signal'),reads=searches().length;
  apiOverrides.set(key,reply('detail-open',['B']));document.querySelector('#board tr[data-task="A/g/t"]').click();await flush();
  assert.equal(updating.aborted,true);assert.equal(run('state.selected'),'A/g/t');assert.equal($('detail').hidden,false);
  assert.equal(searches().length,reads+1,'opening detail must replace the unfinished search refresh');
  assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['B/g/t']);
  reject(new Error('late detail search error'));await pending;await flush();
  assert.doesNotMatch($('toasts').textContent,/late detail search error/);
  $('close-detail').onclick();await flush();
  console.log('PASS same-query detail addresses: initial search survives close, refresh survives open, cancelled old success/error never applies');
 }
 {
  await move('/tasks?project=B&view=status');let reject;
  apiOverrides.set(key,new Promise((_,no)=>reject=no));const entering=move('/tasks?project=B&q=external-query&view=status');await flush();
  reject(new Error('external first search failed'));await entering;
  assert.match($('board-search-status').textContent,/external first search failed/);assert.equal($('detail').hidden,true);
  let before=searches().length;
  apiOverrides.set(key,reply('external-query',['B']));await run('refresh()');await flush();
  assert.equal(searches().length,before+1,'manual refresh must reread a failed external selected query');
  assert.deepEqual(document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task),['B/g/t']);
  assert.equal($('board-search-status').hidden,true);
  apiOverrides.set(key,Promise.reject(new Error('external update failed')));await tables(['tasks'],'B');await flush();
  assert.match($('board-search-status').textContent,/external update failed/);
  document.hidden=true;F.dispatch('visibilitychange',{});await flush();before=searches().length;
  apiOverrides.set(key,reply('external-query',[]));
  document.hidden=false;F.dispatch('visibilitychange',{});await flush();
  assert.equal(searches().length,before+1,'visibility return must reread the external selected query once without a new table signal');
  assert.match($('content').textContent,/일치하는 Task가 없습니다/);assert.equal($('board-search-status').hidden,true);
  assert.equal(new URL(searches().at(-1),'http://fixture.invalid').searchParams.get('project'),'B');
  assert.equal(new URL(searches().at(-1),'http://fixture.invalid').searchParams.get('q'),'external-query');
  console.log('PASS external selected query: manual refresh after first failure and visibility return after update failure reread the current scope');
 }
 apiOverrides.delete(key);await move('/tasks');const blankReads=searches().length;
 await tables(['tasks']);await run('refresh()');await flush();assert.equal(searches().length,blankReads,'clear query must not read');
 for(const node of [...$('toasts').children])node.remove();run('clearAreaError()');
 console.log('PASS board search: server-only keys survive SSE; spec-only invalidation, dirty follow-up, hidden return/manual refresh, partial versus zero, old success/error cancellation and same-query failure continuity');
}
await move('/tasks');n=requests.length;await tables(['design_turns']);await tables(['usage']);await flush();assert.equal(requests.length,n);
await move('/design/1');n=requests.length;await tables(['design_turns']);await flush();assert.deepEqual(requests.slice(n),['/api/design']);
const usage={available:true,home_available:true,from:'2026-01-01T00:00:00Z',to:'2026-01-02T00:00:00Z',zone:'UTC',bucket:'day',by:'provider',filters:{},facets:{},total:{coverage:{total:0}},rows:[],series:[],quotas:[],observations:[],relations:[]};
apiOverrides.set('/api/usage',usage);await move('/usage?from=2026-01-01T00%3A00%3A00Z&to=2026-01-02T00%3A00%3A00Z&zone=UTC');
const usagePath=requests.findLast(path=>new URL(path,'http://fixture.invalid').searchParams.get('mode')==='analysis');assert.ok(usagePath);assert.equal($('usage-error').textContent,'');assert.match($('content').textContent,/기록된 요청이 없습니다/);
n=requests.length;await tables(['usage']);await flush();assert.deepEqual(requests.slice(n),[usagePath]);n=requests.length;await tables(['events','runs']);await flush();assert.deepEqual(requests.slice(n),[],'model commits must not recalculate the usage analysis');
let release;apiOverrides.set('/api/usage',new Promise(resolve=>release=resolve));n=requests.length;
const firstRead=tables(['usage']);await flush();const secondRead=tables(['usage']),thirdRead=tables(['quota_observations']);await flush();
assert.deepEqual(requests.slice(n),[usagePath],'overlapping panel reads must share their first analysis round');
apiOverrides.set('/api/usage',usage);release(usage);await Promise.all([firstRead,secondRead,thirdRead]);await flush();assert.deepEqual(requests.slice(n),[usagePath,usagePath],'queued table changes require exactly one later analysis round');
apiOverrides.set('/api/compare',{compares:[]});await move('/compare');n=requests.length;await tables(['runs']);await flush();assert.deepEqual(requests.slice(n),['/api/compare']);
console.log('PASS fixed table scopes: only visible design, usage and compare panels read; never board/snapshot');
// The reopened stream's own base carries no provider rows, so the account rows need one explicit base.
await frame('base',{sources:[baseFor('A')]});await flush();
const settings={login:{seq:1,active:false},accounts:[],roles:{},models:{},credits:{},retro:{},revision:'1'};
apiOverrides.set('/api/settings',settings);apiOverrides.set('/api/settings/models',{});apiOverrides.set('/api/settings/budget',{error:'isolated'});apiOverrides.set('/api/settings/cache',{days:7,since:null,rows:[]});
n=requests.length;await move('/settings/accounts');await flush();
assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/settings')),['/api/settings?profiles=1']);
for(const success of [true,false]) {
 run('state.loginPending={provider:"codex",seq:1}');
 settings.accounts=success?[{provider:'codex',key:'codex',rank:1,state:'active',connected:true}]:[];
 settings.login_error=success?null:{provider:'codex',message:'fixture login denied',at:'2026-10-17T00:00:00Z'};
 n=requests.length;await tables(['login']);await flush();
 assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/settings')),['/api/settings?profiles=1']);assert.equal(run('state.loginPending'),null);
 assert.ok(!requests.slice(n).some(p=>p.startsWith('/api/project-board')));
 if(!success)assert.match($('content').textContent,/fixture login denied/);
}
await move('/settings/notify');n=requests.length;await run('view(state.serial)');await flush();
assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/settings')),['/api/settings']);
await move('/tasks');run('state.loginPending={provider:"codex",seq:1}');settings.accounts=[{provider:'codex',key:'codex',rank:1,state:'active',connected:true}];settings.login_error=null;
n=requests.length;await tables(['login']);await flush();
assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/settings')),['/api/settings']);assert.equal(run('state.loginPending'),null);
console.log('PASS profile query: settings entry and full login reads opt in; notification partial and off-screen login reads do not');

await move('/tasks');const third={id:'C',name:'Third',path:'/isolated/C',current:false};projects.push(third);rows.push({...rows[1],project:'C',project_name:'Third',title:'New source'});
n=requests.length;await tables(['projects'],'C');await flush();assert.equal(requests.slice(n).filter(p=>p==='/api/projects').length,1);
assert.match(run('projectStreams.get("C").path'),/B%2CC/);assert.match($('content').textContent,/New source/);
await move('/done?project=B&view=tasks');await flush();assert.ok(run('projectStreams.has("B")'));
n=requests.length;await tables(['projects'],'C');await flush();
assert.equal(requests.slice(n).filter(p=>p==='/api/projects').length,1);
assert.equal(requests.slice(n).filter(p=>p.startsWith('/api/project-done?project=B&')).length,1,'registry changes must refresh the visible done page even when tagged with another source');
const completed={...rows[1],title:'Completed by external push',status:'done'};rows[1]=completed;
n=requests.length;await delta('B',[completed]);await tables(['tasks'],'B');await flush();
assert.match($('content').textContent,/Completed by external push/);
assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/')),['/api/project-done?project=B&q=&view=tasks&sort=completed&dir=desc&page=1']);
assert.equal(timers.size,0,'no browser periodic refresh timer');
console.log('PASS registry base subscription and external completed-page update; zero refresh intervals');
run('let rowReloads=0;location.reload=()=>rowReloads++');
const engine=JSON.parse(run('JSON.stringify(state.snapshot.engine)'));
await frame('rows',{source:'A',engine:{...engine,ui_revision:'engine-only'}});
assert.equal(run('rowReloads'),0,'binary revision changes must not reload identical console files');
const styles=()=>document.querySelectorAll('link[rel="stylesheet"]');
const consoleStyles=()=>styles().filter(link=>new URL(link.href).pathname==='/static/console.css');
const originalStyles=styles(),webAwesome=originalStyles.find(link=>new URL(link.href).pathname.startsWith('/static/webawesome/'));
assert.ok(webAwesome,'the fixture must load the Web Awesome theme');
const webAwesomeHref=webAwesome.href,oldConsole=consoleStyles()[0];
assert.deepEqual(originalStyles,[webAwesome,oldConsole],'Web Awesome must precede console token overrides');
await frame('rows',{source:'A',engine:{...engine,ui_style:'style-b'}});
const links=consoleStyles();
assert.equal(links.length,2,'keep the old stylesheet until the new one loads');
assert.equal(links[0],oldConsole);
assert.equal(links[1].href,'http://fixture.invalid/static/console.css?v=style-b');
assert.deepEqual(styles(),[webAwesome,oldConsole,links[1]],'loading console CSS must preserve the Web Awesome object and order');
assert.equal(webAwesome.href,webAwesomeHref);
await frame('rows',{source:'A',engine:{...engine,ui_style:'style-b'}});
assert.deepEqual(styles(),[webAwesome,oldConsole,links[1]],'same style must not insert twice or replace Web Awesome');
assert.equal(run('rowReloads'),0);
links[1].onload();assert.deepEqual(styles(),[webAwesome,links[1]]);
assert.equal(webAwesome.href,webAwesomeHref,'loaded console CSS must not remove or rewrite the immutable Web Awesome theme');
await frame('rows',{source:'A',engine:{...engine,ui_page:'page-b'}});
await frame('rows',{source:'A',engine:{...engine,ui_page:'page-b'}});
assert.equal(run('rowReloads'),1,'a changed page in rows reloads exactly once');
console.log('PASS UI hashes: revision ignored, CSS loads before old link removal without reload, page rows reload once');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped console assets, isolated VM DOM/API frames; layout not tested`);

providerRows=[{id:'orca',name:'Orca',login:false,key:true,connected:true},...providerRows];
await frame('rows',{source:'A',providers:providerRows});await flush();
const {readFile}=await import('node:fs/promises');
// A separate DOM keeps the board fixture unchanged.
const {root:designRoot,timers:designTimers,composeRecords,composeWrites}=await import('./rows_dom.mjs');
globalThis.window.addEventListener??=()=>{};globalThis.window.removeEventListener??=()=>{};
Object.getPrototypeOf(designRoot).hasAttribute=function(name){return this.getAttribute(name)!==undefined;};
globalThis.rowsViews=F.V;
const designCode=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.rowsViews;');
const D=await import('data:text/javascript;base64,'+Buffer.from(designCode).toString('base64'));
const detail={chat:{id:7,pending:true,model:{provider:'codex',model:'outside',effort:'high',service_tier:'priority',context_tokens:200}},turns:[{id:70,text:'question',delivery:'running',run_id:700,model:{provider:'codex',model:'earlier',effort:'low',context_tokens:200},created_at:'2026-10-17T00:00:00Z'}]};
const five=['low','medium','high','xhigh','max'];
const config={roles:{reviewer:[{provider:'codex',model:'fixture',effort:'high'}],implementer:[{provider:'claude',model:'opus',effort:'ultra'}]},models_shown:['codex:saved','claude:unknown-cap','claude:opus','claude:disabled'],models:{orca:[{id:'ocean'}],codex:[{id:'saved',reasoning_efforts:['high'],service_tiers:[{id:'priority',name:'Fast'}]}],claude:[{id:'unknown-cap'},{id:'opus',reasoning_efforts:five,service_tiers:[]},{id:'disabled',reasoning_efforts:[],service_tiers:[]}],xai:[{id:'grok',reasoning_efforts:['low','medium','high','xhigh'],service_tiers:[]}]}};
const designReads=[],modelPosts=[],choicePosts=[],closePosts=[],composerPosts=[],modelFailures=[];let modelReply=null,fetchedRuns=[],delayRead=null,designValid=true,choiceReply={status:200},closeReply={status:200},choiceReload=()=>{},composerReply={status:503,error:'결과 확인 필요'};
// The console fixture realm has no height, so each row is sized as one fixture line.
const consoleDraw=run('drawLogRun');
const fitRow=node=>{if(!Number.isFinite(node.height))Object.defineProperty(node,'height',{value:20,configurable:true});};
const drawRows=(section,entry,key)=>{const after=consoleDraw(section,entry,key);for(const node of section.children){fitRow(node);for(const child of node.children)fitRow(child);}return after;};
const api=D.create(async path=>{
 designReads.push(path);
 if(path==='/api/design')return {chats:[detail.chat]};
 if(path==='/api/design/7'||path==='/api/design/7?project=B')return structuredClone(detail);
 if(path==='/api/settings')return config;
 if(path==='/api/settings/models')assert.fail('chat queried live models');
 if(path.startsWith('/api/log/')) {
  if(delayRead)return await delayRead;
  const query=new URL(path,'http://fixture.invalid').searchParams,after=Number(query.get('after')||0),wanted=Number(query.get('run'));
  return fetchedRuns.filter(run=>run.run===wanted).map(run=>({...run,events:run.events.filter(event=>event.seq>after)}));
 }
 throw Error('unexpected design read '+path);
},async(path,body,source)=>{if(path==='/design/choice/close'){closePosts.push({body:structuredClone(body),source});if(closeReply instanceof Error)throw closeReply;return await closeReply;}if(['/design/stop','/design/send'].includes(path)){composerPosts.push({path,body:structuredClone(body)});return await composerReply;}if(path==='/design/choice/answer'){choicePosts.push(structuredClone(body));return await choiceReply;}assert.equal(path,'/design/model');assert.equal(body.chat,7);modelPosts.push(structuredClone(body));if(modelReply)return modelReply;detail.chat.model=structuredClone(body.model);return {status:200,model:detail.chat.model};},()=>{},error=>{if(!modelReply)assert.fail(error.message);modelFailures.push(error.message);},()=>choiceReload(),drawRows);
await move('/design/7');
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
Object.assign(run('design'),{log:api.log,refreshLogs:api.refreshLogs});
assert.equal(designReads.filter(p=>p==='/api/settings').length,1);
const modelButton=globalThis.document.getElementById('design-model');modelButton.onclick();globalThis.document.getElementById('design-model-name').click();
const designOptions=()=>designRoot.querySelector('#design-model-list').querySelectorAll('[role=option]');
assert.deepEqual(designOptions().map(n=>n.dataset.value),['orca:ocean','codex:outside','codex:saved','claude:disabled','claude:opus','claude:unknown-cap','xai:grok']);
const first=designOptions()[0];
assert.equal(first.textContent,'ocean');
assert.equal(first.parentElement.getAttribute('aria-label'),'Orca');
console.log('PASS design provider registry: Orca model appears in snapshot order');
assert.equal(modelButton.textContent,'outside · high');assert.equal(modelButton.title,'codex / outside');
assert.equal(modelButton.designModel.service_tier,'priority');assert.equal(globalThis.document.getElementById('design-fast').hidden,true);
designRoot.querySelector('#design-model-list').querySelector('[data-value="claude:unknown-cap"]').click();
assert.equal(modelButton.designModel.effort,'high','unconfirmed capabilities cleared the chosen effort');
assert.match(globalThis.document.getElementById('design-effort-note').textContent,/지원 미확인/);
const control=id=>globalThis.document.getElementById(id);
const composerState=(label,sendHidden,sendDisabled,stopHidden,stopDisabled)=>{
 const send=control('design-send'),stop=control('design-stop');
 assert.deepEqual([send.hidden,send.disabled,stop.hidden,stop.disabled],[sendHidden,sendDisabled,stopHidden,stopDisabled],label);
 assert.equal(Number(!send.hidden)+Number(!stop.hidden),1,label+' must show exactly one action');
};
const pickDesign=async value=>{if(!control('design-model-menu').matches(':popover-open'))control('design-model').click();if(!control('design-model-side').matches(':popover-open'))control('design-model-name').click();const option=designOptions().find(n=>n.dataset.value===value);assert.equal(option.textContent,value.slice(value.indexOf(':')+1),'option text must be the model id alone');option.click();await flush();assert.equal(control('design-model').textContent,value.slice(value.indexOf(':')+1)+' · '+modelPosts.at(-1).model.effort);assert.equal(control('design-model').title,value.replace(':',' / '));};
const fastShown=shown=>{assert.equal(control('design-fast-state'),null);assert.equal(control('design-model').querySelector('[data-icon=down]'),null);const button=control('design-fast');assert.equal(button.hidden,!shown);const note=control(button.getAttribute('aria-describedby'));assert.equal(note.hidden,true,'Fast description must not occupy a visible line');if(shown){assert.equal(button.title,'Fast: 추가 사용량이 생길 수 있습니다.');assert.match(note.textContent,/Fast: 추가 사용량/);}};
const pressFast=async()=>{const button=control('design-fast'),before=button.getAttribute('aria-pressed');button.onclick();await flush();assert.equal(button.getAttribute('aria-pressed'),String(before!=='true'));assert.equal(modelPosts.at(-1).model.service_tier,before==='true'?'default':'priority');};
fastShown(false);assert.equal(control('design-effort-ticks').children.length,1);
await pickDesign('claude:opus');
assert.equal(modelPosts.at(-1).model.effort,'ultra');assert.match(control('design-effort-note').textContent,/ultra · 지원 목록에 없음/);
assert.equal(control('design-reasoning').disabled,false);assert.equal(control('design-reasoning').max,'4');
assert.deepEqual(control('design-effort-ticks').children.map(n=>n.getAttribute('label')),five);fastShown(false);
control('design-model').click();
assert.equal(control('design-model-menu').matches(':popover-open'),true);
control('design-reasoning').value='4';control('design-reasoning').dispatchEvent({type:'input'});await flush();
assert.equal(modelPosts.at(-1).model.effort,'max');
assert.equal(control('design-model').textContent,'opus · max');assert.equal(control('design-effort-name').textContent,'max');
assert.equal(control('design-model').getAttribute('aria-label'),'모델 claude/opus · 추론 max · 컨텍스트 측정값 없음');
assert.equal(control('design-model-menu').matches(':popover-open'),true);
const designTrack=(gaps,at)=>{assert.equal(control('design-reasoning').style['--gaps'],String(gaps));assert.equal(control('design-reasoning').style['--at'],String(at));};
control('design-reasoning').value='1';control('design-reasoning').oninput();await flush();designTrack(4,1);assert.equal(modelPosts.at(-1).model.effort,'medium');
await pickDesign('xai:grok');assert.equal(control('design-reasoning').max,'3');
control('design-reasoning').value='3';control('design-reasoning').oninput();await flush();designTrack(3,3);assert.equal(modelPosts.at(-1).model.effort,'xhigh');
await pickDesign('codex:saved');designTrack(1,0);assert.equal(control('design-reasoning').max,'0');assert.equal(control('design-reasoning').disabled,false);fastShown(true);await pressFast();await pressFast();
control('design-model').click();control('design-text').value='저장 실패 중 작성';modelReply={status:503,error:'모델 저장 실패'};const failedAt=modelPosts.length;await pressFast();
assert.equal(modelPosts.length,failedAt+1);assert.equal(control('design-fast').getAttribute('aria-pressed'),'true');assert.equal(control('design-text').value,'저장 실패 중 작성');assert.equal(control('design-model-menu').matches(':popover-open'),true);assert.deepEqual(modelFailures,['모델 저장 실패']);modelReply=null;
await pickDesign('claude:disabled');
assert.equal(modelPosts.at(-1).model.effort,'high','empty capability list cleared effort in /design/model');
assert.equal(control('design-reasoning').disabled,true);assert.equal(control('design-reasoning').max,'0');designTrack(1,0);assert.match(control('design-effort-note').textContent,/high · 강도 미지원/);fastShown(false);
console.log('PASS design slider variables: five/index 1, four/index 3, zero and one level; one level enabled, zero disabled');
console.log('PASS design capabilities: five Claude levels, Codex-only confirmed Fast, unknown/empty current value, outside saved effort preserved then slider changes it; /design/model bodies retain nonempty effort');
const designLine=(seq,text,open=true)=>({run:700,header:`run 700 theora-designer/designer/a1/design-r1 [${open?'running':'succeeded'}]`,open,events:text?[{seq,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text}]:[]});
const designFrame=runs=>({goal:'theora-designer',task:'designer',runs,after:999});
let dn=designReads.length;n=requests.length;
await frame('log',designFrame([designLine(1,'design push one')]));await flush();
assert.match(designRoot.querySelector('.design-progress-log').textContent,/design push one/);
assert.equal(designReads.length,dn);assert.equal(requests.length,n,'push re-read the board or panel');
await frame('log',designFrame([designLine(1,'design push one'),designLine(2,'design push two')]));await flush();
assert.match(designRoot.querySelector('.design-progress-log').textContent,/design push two/);
assert.equal(designRoot.querySelectorAll('.event').length,2,'duplicate design seq appended');
for(const foreign of [{project:'B'},{goal:'g',task:'t'},{runs:[{...designLine(3,'wrong run'),run:701}]}])await frame('log',{...designFrame([designLine(3,'wrong identity')]),...foreign});
await flush();assert.doesNotMatch(designRoot.textContent,/wrong/);assert.equal(designReads.length,dn);
assert.ok(![...designTimers.values()].some(timer=>timer.ms===2000),'2s progress polling still exists');
for(const timer of designTimers.values())timer.fn();await flush();assert.equal(designReads.length,dn,'elapsed clock performed a read');
const designClock=()=>[...designTimers.values()].filter(timer=>timer.ms===1000).length;assert.ok(designClock(),'a running turn has no elapsed clock');
globalThis.document.hidden=true;globalThis.document.dispatchEvent({type:'visibilitychange'});assert.equal(designClock(),0,'a hidden tab kept the design elapsed clock');
globalThis.document.hidden=false;globalThis.document.dispatchEvent({type:'visibilitychange'});assert.ok(designClock(),'the return did not restart the design elapsed clock');await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
assert.equal(designReads.filter(p=>p.includes('?run=')).length,1,'ordinary panel redraw re-read a loaded log');
assert.equal(designReads.filter(p=>p==='/api/settings').length,1,'chat refresh re-read settings');
assert.equal(designReads.filter(p=>p==='/api/settings/models').length,0);
fetchedRuns=[designLine(3,'gap after reconnect')];dn=designReads.length;n=requests.length;
document.hidden=true;F.dispatch('visibilitychange',{});
assert.ok(!run('events'),'a hidden tab kept the engine stream');assert.equal(run('projectStreams.size'),0);
await flush();assert.equal(designReads.length,dn);assert.equal(requests.length,n,'closing the streams read');
document.hidden=false;F.dispatch('visibilitychange',{});await flush();
assert.deepEqual(designReads.slice(dn),['/api/log/theora-designer/designer?run=700&after=2']);
assert.match(designRoot.textContent,/gap after reconnect/);
let finishGap;delayRead=new Promise(resolve=>finishGap=resolve);
const gap=api.refreshLogs();await flush();
const pendingPush=frame('log',designFrame([designLine(5,'push during read')]));await flush();
finishGap([designLine(4,'delayed gap')]);await Promise.all([gap,pendingPush]);await flush();delayRead=null;
assert.match(designRoot.textContent,/delayed gap/);assert.match(designRoot.textContent,/push during read/);
await frame('log',designFrame([designLine(5,'',false)]));await flush();
assert.equal(designRoot.querySelector('section').className.includes('run-open'),false,'run close header was lost');
await api.refreshLogs();assert.ok(designReads.at(-1).endsWith('&after=5'));
designValid=false;dn=designReads.length;
await frame('log',designFrame([designLine(6,'push during detail refresh')]));await flush();
assert.match(designRoot.textContent,/push during detail refresh/);assert.equal(designReads.length,dn);
designValid=true;
await api.refreshLogs();assert.ok(designReads.at(-1).endsWith('&after=6'));
await move('/tasks');dn=designReads.length;await frame('log',designFrame([designLine(7,'hidden design')]));await flush();
assert.doesNotMatch(designRoot.textContent,/hidden design/);assert.equal(designReads.length,dn);
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
assert.equal(designTimers.size,0);
await move('/design/7');globalThis.location.pathname='/design/7';dn=designReads.length;
let finishInitial;delayRead=new Promise(resolve=>finishInitial=resolve);
await api.draw(designRoot,7,'running',()=>globalThis.location.pathname==='/design/7');await flush();
const delayedBase=frame('base',{sources:[baseFor('A')]});await flush();
fetchedRuns=[designLine(11,'committed before base')];delayRead=null;
finishInitial([designLine(10,'old initial read')]);await delayedBase;await flush();
assert.deepEqual(designReads.slice(dn).filter(p=>p.includes('?run=')),[
 '/api/log/theora-designer/designer?run=700&after=0',
 '/api/log/theora-designer/designer?run=700&after=10'
],'base must fill the gap after the earlier GET finishes');
assert.match(designRoot.textContent,/old initial read/);assert.match(designRoot.textContent,/committed before base/);
const workEvent=(seq,fields)=>({seq,at:'2026-10-17T00:00:00Z',...fields});
const commentary=(seq,op,text='',item=0)=>workEvent(seq,{kind:'note',design_stream:'commentary',request:1,attempt:1,item,op,text});
const pushWork=async events=>{await frame('log',designFrame([{...designLine(0,''),events}]));await flush();};
const firstTool=workEvent(12,{kind:'tool_call',call:'first',label:'read_file',text:'first.go'});
await pushWork([firstTool,commentary(13,'begin','읽는 중 <b>원문</b> ')]);
const paragraph=designRoot.querySelector('.log-commentary');
assert.equal(paragraph.textContent,'읽는 중 <b>원문</b>');assert.equal(paragraph.querySelector('b'),null);
await pushWork([commentary(14,'append','다음\n\n')]);
assert.equal(designRoot.querySelector('.log-commentary'),paragraph);
assert.equal(paragraph.textContent,'읽는 중 <b>원문</b> 다음','append lost stored trailing space');
await pushWork([commentary(14,'append','다음\n\n'),workEvent(15,{kind:'tool_call',call:'second',label:'search',text:'second.go'}),commentary(16,'begin','없어질 문단',1),commentary(17,'reset','',1)]);
const workLog=designRoot.querySelector('.design-progress-log');
designRoot.querySelector('.design-progress-head').onclick();assert.equal(workLog.hidden,false);
const workRows=workLog.querySelector('section').children.filter(node=>['event','log-commentary'].includes(node.className)).slice(-3);
assert.deepEqual(workRows.map(node=>node.className),['event','log-commentary','event']);
assert.match(workRows[0].textContent,/first.go/);assert.match(workRows[2].textContent,/second.go/);
assert.equal(designRoot.querySelector('.design-progress-activity').textContent,'검색하는 중 · second.go');
assert.equal(workLog.querySelectorAll('.log-commentary').length,1);assert.doesNotMatch(workLog.textContent,/없어질 문단/);
assert.equal(paragraph.textContent,'읽는 중 <b>원문</b> 다음','duplicate append was applied twice');
await pushWork([commentary(18,'begin','바꾼 문단 '),commentary(19,'end')]);assert.equal(paragraph.textContent,'바꾼 문단');
await pushWork([commentary(20,'truncated')]);assert.equal(paragraph.textContent,'바꾼 문단\n미리보기 한도 도달');
console.log('PASS commentary work log: tool/paragraph/tool seq order, incremental append and dedup, literal HTML, reset, begin replacement, end and truncation');
const followTurn=(id,run)=>({id,text:'follow '+id,delivery:'running',run_id:run,created_at:'2026-10-17T00:00:00Z'});
const followRuns=(run,seqs)=>[{run,header:`run ${run} theora-designer/designer/a1/design-r1 [running]`,open:true,events:seqs.map(([seq,text])=>workEvent(seq,{kind:'tool_call',call:'c'+seq,label:'read_file',text}))}];
const followPush=async(run,seqs)=>{await frame('log',{goal:'theora-designer',task:'designer',runs:followRuns(run,seqs),after:999});await flush();};
const followBox=id=>designRoot.querySelector(`[data-message="${id}:answer"]`).querySelector('.design-progress-log');
const followHead=id=>designRoot.querySelector(`[data-message="${id}:answer"]`).querySelector('.design-progress-head');
detail.turns=[detail.turns[0],followTurn(76,716)];fetchedRuns=followRuns(716,[[101,'one'],[102,'two'],[103,'three']]);
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
const box76=followBox(76),bottom76=()=>box76.scrollHeight-box76.clientHeight;
assert.equal(box76.hidden,true);
followHead(76).onclick();await flush();
assert.equal(box76.scrollTop,0,'first open must start at the top');assert.ok(bottom76()>0,'fixture box must overflow');
box76.scrollTop=bottom76();await followPush(716,[[104,'four']]);
assert.ok(box76.scrollTop>=bottom76(),'an open box at its bottom must follow');
const held=bottom76()-60;box76.scrollTop=held;await followPush(716,[[105,'five']]);
assert.equal(box76.scrollTop,held,'reading above the bottom must keep the offset');
box76.scrollTop=bottom76();followHead(76).onclick();
assert.equal(box76.hidden,true);assert.equal(box76.scrollTop,0,'the hidden box dropped its offset');
await followPush(716,[[106,'six']]);
followHead(76).onclick();await flush();
assert.ok(box76.scrollTop>=bottom76(),'reopening resumes following at the new bottom');
assert.match(box76.textContent,/six/,'a row pushed while folded belongs to the reopened log');
const above=bottom76()-60;box76.scrollTop=above;followHead(76).onclick();await followPush(716,[[107,'seven']]);followHead(76).onclick();await flush();
assert.equal(box76.scrollTop,above,'reopening restores the fold-time offset');
detail.turns=[detail.turns[0],detail.turns[1],followTurn(77,717)];fetchedRuns=[];
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
const box77=followBox(77);followHead(77).onclick();await flush();
assert.equal(box77.scrollTop,0);await followPush(717,[[201,'a'],[202,'b'],[203,'c']]);
assert.equal(box77.scrollTop,0,'the first rows of an open box start at the top');assert.ok(box77.scrollHeight-box77.clientHeight>0);
box77.scrollTop=0;followHead(77).onclick();assert.equal(box77.hidden,true,'folding did not hide the log');
detail.turns[2].answer='finished while folded';detail.turns[2].delivery='done';
detail.turns.push({...followTurn(78,718),answer:'already completed',delivery:'done'});
fetchedRuns=[...followRuns(717,[[201,'a'],[202,'b'],[203,'c'],[204,'offline gap']]),...followRuns(718,[[301,'never read before']])];
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
const foldedReads=designReads.length;
await frame('base',{sources:[baseFor('A')]});await flush();
assert.equal(designReads.slice(foldedReads).filter(path=>/run=(717|718)\b/.test(path)).length,0,'base read a folded completed progress');
const openReads=designReads.length;followHead(77).onclick();await flush();
assert.deepEqual(designReads.slice(openReads),['/api/log/theora-designer/designer?run=717&after=203']);
assert.match(box77.textContent,/offline gap/);assert.equal(box77.querySelectorAll('.event').length,4,'reopening lost the gap or duplicated old rows');
assert.equal(box77.scrollTop,0,'incremental reopening moved the saved reading offset');
followHead(77).onclick();followHead(77).onclick();await flush();assert.equal(box77.querySelectorAll('.event').length,4,'reopening read the same rows twice');
const firstFoldRead=designReads.length;followHead(78).onclick();await flush();
assert.deepEqual(designReads.slice(firstFoldRead),['/api/log/theora-designer/designer?run=718&after=0']);
assert.match(followBox(78).textContent,/never read before/);
console.log('PASS folded progress: base skips never-read and formerly-pending completed logs, reopening fills after its saved cursor once without duplicate rows or a moved offset');
detail.turns=[detail.turns[0]];fetchedRuns=[];
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
console.log('PASS work log follow: first open and first fill at the top, bottom follows push, offset held above bottom, fold remembers follow state and offset through a folded push');
await move('/tasks');globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
assert.equal(designTimers.size,0);
console.log('PASS delayed initial GET then base: fresh read uses the applied run cursor and fills the gap');
console.log('PASS design log push: append/dedup, source/run/visibility isolation, run close, base cursor gap and in-flight ordering; zero 2s polling timers');
globalThis.location.pathname='/design/7';detail.chat.kind='telegram';detail.turns=[];
await api.draw(designRoot,7,'running',()=>globalThis.location.pathname==='/design/7');await flush();
assert.ok(designRoot.querySelector('.design-layout'));
await pickDesign('claude:opus');fastShown(false);
assert.deepEqual(control('design-effort-ticks').children.map(n=>n.getAttribute('label')),five);
assert.equal(modelPosts.at(-1).model.effort,'ultra');assert.match(control('design-effort-note').textContent,/ultra · 지원 목록에 없음/);assert.equal(control('design-reasoning').disabled,false);
control('design-model').click();
control('design-reasoning').value='0';control('design-reasoning').dispatchEvent({type:'input'});await flush();assert.equal(modelPosts.at(-1).model.effort,'low');
assert.equal(control('design-model').textContent,'opus · low');assert.equal(control('design-effort-name').textContent,'low');
assert.equal(control('design-model').getAttribute('aria-label'),'모델 claude/opus · 추론 low · 컨텍스트 측정값 없음');
assert.equal(control('design-model-menu').matches(':popover-open'),true);
await pickDesign('codex:saved');fastShown(true);await pressFast();await pressFast();
await pickDesign('claude:unknown-cap');fastShown(false);assert.equal(control('design-effort-ticks').children.length,1);assert.match(control('design-effort-note').textContent,/high · 지원 미확인/);
await pickDesign('claude:disabled');assert.equal(modelPosts.at(-1).model.effort,'high');assert.match(control('design-effort-note').textContent,/강도 미지원/);
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
console.log('PASS Telegram chat capabilities: five Claude levels/Fast hidden, confirmed Codex Fast, unknown current only, outside saved effort preserved and slider enabled, empty-list /design/model retains effort');

globalThis.location.pathname='/design/7';
const cardData={questions:[
 {title:'어떻게 진행할까요?',description:'방법 설명',recommended:'a',options:[{id:'a',label:'첫째',description:'차례대로'},{id:'b',label:'둘째'}]},
 {title:'두 번째 질문',recommended:'b',options:[{id:'a',label:'가'},{id:'b',label:'나'}]}
]};
const drawChoices=async()=>{await api.draw(designRoot,7,'running',()=>globalThis.location.pathname==='/design/7');await flush();};
detail.chat.pending=false;detail.chat.pending_choice=0;
await drawChoices();
control('design-text').value='카드 전 작성값';control('design-text').dispatchEvent({type:'input'});await flush();
detail.chat.pending_choice=73;
detail.turns=[
 {id:71,text:'첫 질문',answer:'질문입니다',delivery:'done',decision:cardData,created_at:'2026-10-17T00:00:00Z'},
 {id:72,kind:'answer',source_turn_id:71,created_at:'2026-10-17T00:03:00Z',text:'어떻게 진행할까요?: <b>첫째</b>\n두 번째 질문: 직접\n  어떻게 진행할까요?: 가짜',answer:'이어갑니다',delivery:'done',attachments:[{id:720,name:'shot.png',mime:'image/png',size:1234}]},
 {id:73,text:'다음 질문',answer:'또 질문입니다',delivery:'done',decision:cardData},
 {id:74,text:'닫힌 질문',answer:'취소됨',delivery:'done',decision:cardData},
 {id:75,text:'옛 질문',answer:'옛 답',delivery:'done',decision:{questions:[{title:'옛 질문 제목',options:[{id:'a',label:'하나'}]}]}},
 {id:76,kind:'answer',source_turn_id:75,text:'# Choice answer · source 75\noption: a\n\n# Question\n{}',answer:'이어갑니다',delivery:'done'}
];
await drawChoices();
const answeredCard=designRoot.querySelector('[data-choice="71"]');
const answeredLines=answeredCard.querySelectorAll('.design-choice-answer');
assert.equal(answeredLines.length,2);
assert.equal(answeredLines[0].textContent,'✓ 어떻게 진행할까요?: <b>첫째</b>');
assert.equal(answeredLines[1].textContent,'✓ 두 번째 질문: 직접\n  어떻게 진행할까요?: 가짜');
assert.equal(answeredCard.querySelector('b'),null,'answer was interpreted as HTML');
assert.equal(answeredCard.querySelectorAll('input').length,0);
assert.equal(answeredCard.querySelectorAll('button[data-photo-id]').length,1);
assert.equal(designRoot.querySelector('[data-message="72:user"]'),null);
assert.equal(designRoot.querySelector('[data-thread-turn="72"]').querySelector('.design-queue'),null);
assert.deepEqual(designRoot.querySelectorAll('[data-delivery="72"]'),[answeredCard.querySelector('[data-delivery="72"]')]);
const answerMeta=answeredCard.querySelector('.design-choice-meta').children.filter(n=>n.tagName!=='#text');
assert.deepEqual(answerMeta.map(n=>n.tagName),['time','span']);
assert.equal(answerMeta[0].getAttribute('datetime'),'2026-10-17T00:03:00Z');
assert.match(answerMeta[0].textContent,/^\d\d:\d\d$/);
assert.equal(answerMeta[1].dataset.delivery,'72');
assert.equal(answerMeta[1].querySelector('[role=img]').getAttribute('aria-label'),'반영됨');
const answerFile=answeredCard.querySelector('.design-file');
assert.equal(answerFile.dataset.photoId,'720');
assert.equal(answerFile.querySelector('img').getAttribute('src'),'/api/design/attachment/720');
assert.match(answerFile.getAttribute('aria-label'),/shot\.png/);
assert.deepEqual(designRoot.querySelectorAll('.design-file'),[answerFile],'answer attachment must appear only inside its card');
assert.ok(designRoot.querySelector('[data-message="72:answer"]'),'the answer turn must keep its assistant reply');
const normalRow=designRoot.querySelector('[data-message="71:user"]');
assert.equal(normalRow.querySelector('.design-message').textContent,'첫 질문');
assert.equal(normalRow.querySelector('.design-choice-reply'),null);
const normalQueue=normalRow.querySelector('.design-queue');
assert.equal(normalQueue.querySelector('time').getAttribute('datetime'),'2026-10-17T00:00:00Z');
assert.equal(normalQueue.querySelector('[data-delivery="71"] [role=img]').getAttribute('aria-label'),'반영됨');
assert.equal(designRoot.querySelector('[data-choice="74"]').querySelectorAll('input,button').length,0);
const oldCard=designRoot.querySelector('[data-choice="75"]');
assert.equal(oldCard.querySelectorAll('[data-user]').length,1);
assert.match(oldCard.textContent,/✓ # Choice answer/);
const oldMeta=oldCard.querySelector('.design-choice-meta');
assert.equal(oldMeta.querySelector('time'),null,'an answer without a timestamp must omit only the time');
assert.equal(oldMeta.querySelector('[data-delivery="76"] [role=img]').getAttribute('aria-label'),'반영됨');
console.log('PASS answered card: answer time and delivery icon inside the card; attachment shown once inside it; no answer user area or outside queue; missing time omitted, normal bubble and queue retained');
const waitingCard=designRoot.querySelector('[data-choice="73"]');
const questionCard=i=>waitingCard.querySelector(`[data-choice-question="${i}"]`);
const radios=i=>questionCard(i).querySelectorAll('[data-choice-option]');
const head=i=>questionCard(i).querySelector('[data-choice-head]');
const field=i=>questionCard(i).querySelector('[data-choice-fieldset]');
const advance=i=>questionCard(i).querySelector('[data-choice-advance]');
const choiceKey=(target,extra={})=>target.dispatchEvent({type:'keydown',bubbles:true,key:'Enter',ctrlKey:true,preventDefault(){this.defaultPrevented=true;},...extra});
assert.equal(waitingCard.className,'design-choice');
const closeButton=waitingCard.querySelector('[data-choice-close]');
assert.ok(closeButton?.checkVisibility());
assert.equal(closeButton.getAttribute('aria-label'),'결정 카드 닫기');assert.equal(closeButton.getAttribute('data-tip'),'결정 카드 닫기');
assert.ok(closeButton.querySelector('[data-icon="x"]'));assert.equal(closeButton.disabled,false);
assert.equal(waitingCard.querySelectorAll('.design-choice').length,0,'questions must not be separate cards');
assert.equal(radios(0).length,2,'only the supplied options are radios');
assert.ok(radios(0).every(r=>r.dataset.choiceOption),'no empty direct-input option');
assert.equal(waitingCard.querySelectorAll('[data-choice-note],input[type="file"]').length,0);
assert.equal(questionCard(0).querySelector('legend').textContent,'답을 선택하세요');
assert.equal(field(1).hidden,true,'a later question shows only its title');
assert.ok([...radios(0)].every(r=>!r.checked),'recommendation selected an answer');
assert.equal(head(0).getAttribute('aria-expanded'),'true');
head(0).click();
assert.equal(head(0).getAttribute('aria-expanded'),'false');
assert.ok([field(0),field(1)].every(n=>n.hidden),'toggling an open question must leave all fields closed');
head(0).click();
assert.equal(head(0).getAttribute('aria-expanded'),'true');
assert.equal(advance(0).checkVisibility(),false,'unselected question has no Next');
radios(0)[0].onchange();await flush();
const firstNote=field(0).querySelector('[data-choice-note]'),noteText='  덧붙인 <글>\n둘째 줄  ';
assert.ok(firstNote);assert.equal(firstNote.tagName.toLowerCase(),'textarea');assert.equal(field(0).querySelectorAll('[data-choice-note]').length,1);
assert.equal(firstNote.parentElement,radios(0)[0].closest('.design-choice-option'));
assert.equal(firstNote.getAttribute('aria-label'),'덧붙이기 (선택)');assert.equal(firstNote.placeholder,'덧붙이기 (선택)');
firstNote.value=noteText;firstNote.dispatchEvent({type:'input'});firstNote.setSelectionRange(2,6,'backward');firstNote.focus();
for(const index of [1,0]) {
 radios(0)[index].onchange();
 assert.equal(field(0).querySelector('[data-choice-note]'),firstNote,'changing an option must move the same note');
 assert.equal(firstNote.parentElement,radios(0)[index].closest('.design-choice-option'));
 assert.equal(field(0).querySelectorAll('[data-choice-note]').length,1);assert.equal(firstNote.value,noteText);
 assert.deepEqual([firstNote.selectionStart,firstNote.selectionEnd,firstNote.selectionDirection],[2,6,'backward']);
 assert.equal(globalThis.document.activeElement,firstNote,'moving the note must restore its focus');
}
assert.equal(waitingCard.querySelectorAll('input[type="file"]').length,0);
assert.equal(field(0).hidden,false,'choosing an option keeps its question open');
assert.equal(advance(0).textContent,'다음 질문');
assert.equal(advance(0).getAttribute('aria-label'),'다음 질문 (Ctrl+Enter)');
choiceKey(firstNote,{isComposing:true});
const noteEnter={type:'keydown',bubbles:true,key:'Enter',preventDefault(){this.defaultPrevented=true;}};
firstNote.dispatchEvent(noteEnter);assert.ok(!noteEnter.defaultPrevented,'Enter must remain a newline');
assert.equal(head(0).getAttribute('aria-expanded'),'true');
assert.equal(choicePosts.length,0,'IME must neither advance nor send');
for(const trigger of [()=>advance(0).click(),()=>choiceKey(firstNote)]) {
 trigger();
 assert.equal(head(0).textContent,'✓ 어떻게 진행할까요?: 첫째');
 assert.equal(head(1).getAttribute('aria-expanded'),'true');
 assert.equal(field(0).hidden,true);assert.equal(field(1).hidden,false);
 assert.equal(globalThis.document.activeElement,head(1));
 assert.equal(choicePosts.length,0,'advancing an incomplete card must not POST');
 head(0).click();
}
head(1).click();
assert.equal(radios(1).length,cardData.questions[1].options.length);assert.ok(radios(1).every(r=>r.dataset.choiceOption));
assert.equal(questionCard(1).querySelector('legend').textContent,'답을 선택하세요');
assert.equal(field(1).querySelector('[data-choice-note]'),null,'an unselected question has no note');
radios(1)[0].onchange();await flush();
const secondNote=field(1).querySelector('[data-choice-note]');
assert.equal(secondNote.parentElement,radios(1)[0].closest('.design-choice-option'));
secondNote.value=' \n\t ';secondNote.dispatchEvent({type:'input'});
assert.equal(waitingCard.querySelectorAll('input[type="file"]').length,0);
const text=control('design-text'),sendButton=control('design-send');
assert.deepEqual(composeRecords.get(7),{text:'카드 전 작성값'});
assert.equal(text.disabled,false);assert.equal(text.value,'카드 전 작성값');
assert.equal(text.placeholder,'글을 보내면 결정 카드가 닫힙니다');
assert.equal(sendButton.hidden,false);assert.equal(control('design-attach').disabled,false);
const focusedRadio=radios(1)[0];focusedRadio.focus();
detail.turns[0].answer+=' 갱신';await drawChoices();
assert.equal(designRoot.querySelector('[data-choice="73"]'),waitingCard);
assert.equal(radios(1)[0],focusedRadio);assert.equal(globalThis.document.activeElement,focusedRadio);
let finishChoice;choiceReply=new Promise(resolve=>finishChoice=resolve);
choiceKey(secondNote,{isComposing:true});assert.equal(choicePosts.length,0);
assert.equal(head(1).getAttribute('aria-expanded'),'true');
choiceKey(secondNote);choiceKey(secondNote);await flush();
assert.equal(choicePosts.length,1,'card Ctrl+Enter must send exactly once while busy');
assert.equal(advance(1).disabled,true);assert.equal(focusedRadio.disabled,true);
assert.equal(firstNote.disabled,true);assert.equal(secondNote.disabled,true,'answer confirmation freezes notes');
assert.equal(text.disabled,false,'checking a card answer must not lock the composer');
assert.equal(waitingCard.querySelector('[data-choice-status]').textContent,'답 확인 중…');
assert.equal(closeButton.disabled,true);closeButton.click();assert.equal(closePosts.length,0,'answer in flight must not close the card');
const posted=choicePosts.at(-1);
assert.deepEqual(posted.answers,[{option_id:'a',text:noteText},{option_id:'b'}]);
assert.equal(posted.source_turn_id,73);assert.equal(posted.option_id,undefined);assert.equal(posted.text,undefined);
finishChoice({status:503,error:'다시 확인하세요'});await flush();
assert.equal(advance(1).getAttribute('aria-label'),'같은 답 재확인');assert.equal(advance(1).disabled,false);
assert.match(waitingCard.querySelector('[data-choice-error]').textContent,/다시 확인하세요/);
assert.equal(firstNote.disabled,true);assert.equal(secondNote.disabled,true,'uncertain answers freeze notes until confirmed');
const oldOpen=head(1).getAttribute('aria-expanded');head(1).click();assert.equal(head(1).getAttribute('aria-expanded'),oldOpen,'retry must freeze editing');
choiceReply={status:409,error:'다른 곳에서 답했습니다'};
let reloads=0;
choiceReload=async()=>{
 if(++reloads>1)return;
 detail.chat.pending_choice=0;detail.turns.push({id:77,kind:'answer',source_turn_id:73,text:'다른 곳의 답',answer:'이어갑니다',delivery:'done'});
 await drawChoices();
};
advance(1).click();await flush();
assert.deepEqual(choicePosts.at(-1),choicePosts.at(-2),'retry changed the original request');
const convergedCard=designRoot.querySelector('[data-choice="73"]');
assert.equal(convergedCard.querySelectorAll('input,button').length,0);
assert.equal(convergedCard.querySelector('[data-user]').textContent,'✓ 다른 곳의 답');
detail.turns.push({id:78,text:'라디오 질문',answer:'또 질문입니다',delivery:'done',decision:cardData});
detail.chat.pending_choice=78;choiceReload=()=>{};await drawChoices();
const radioCard=designRoot.querySelector('[data-choice="78"]'),radioQuestion=i=>radioCard.querySelector(`[data-choice-question="${i}"]`);
radioQuestion(0).querySelectorAll('[data-choice-option]')[0].onchange();
const clearedNote=radioQuestion(0).querySelector('[data-choice-note]');
for(const value of ['지울 글','']){clearedNote.value=value;clearedNote.dispatchEvent({type:'input'});}
radioQuestion(0).querySelector('[data-choice-advance]').click();
radioQuestion(1).querySelectorAll('[data-choice-option]')[0].onchange();await flush();
assert.equal(radioQuestion(1).querySelector('[data-choice-fieldset]').hidden,false,'the last radio answer must remain open');
const radioHead=i=>radioQuestion(i).querySelector('[data-choice-head]');
const radioAdvance=i=>radioQuestion(i).querySelector('[data-choice-advance]');
assert.equal(radioAdvance(1).disabled,false,'option-only answers must enable card Send');
assert.equal(radioAdvance(1).checkVisibility(),true);assert.equal(radioAdvance(1).textContent,'선택 보내기');
assert.equal(radioAdvance(1).getAttribute('aria-label'),'선택 보내기 (Ctrl+Enter)');
assert.equal(control('design-send').hidden,false);
radioHead(1).click();
assert.equal(radioHead(0).getAttribute('aria-expanded'),'false');assert.equal(radioHead(1).getAttribute('aria-expanded'),'false');
choiceReply={status:503,error:'접힌 카드 재확인'};
const radioPosts=choicePosts.length;choiceKey(radioHead(0));await flush();
assert.equal(choicePosts.length,radioPosts+1,'Ctrl+Enter on a folded title did not post the answers');
assert.deepEqual(choicePosts.at(-1).answers,[{option_id:'a'},{option_id:'b'}],'the first displayed options must send the recommendations by id');
assert.equal(radioHead(0).getAttribute('aria-expanded'),'true');
assert.equal(radioAdvance(0).checkVisibility(),true);assert.equal(radioAdvance(0).disabled,false);
const foldedPost=structuredClone(choicePosts.at(-1));assert.ok(foldedPost.request_id);
radioHead(0).click();radioHead(1).click();
assert.equal(radioHead(0).getAttribute('aria-expanded'),'true');assert.equal(radioHead(1).getAttribute('aria-expanded'),'false');
choiceReply={status:200};radioAdvance(0).click();await flush();
assert.equal(choicePosts.length,radioPosts+2);assert.deepEqual(choicePosts.at(-1),foldedPost,'folded card retry changed its request');
{
 const source=90;detail.turns.push({id:source,text:'클릭 질문',answer:'선택하세요',delivery:'done',decision:cardData});
 detail.chat.pending_choice=source;await drawChoices();
 const card=designRoot.querySelector(`[data-choice="${source}"]`),questions=card.querySelectorAll('[data-choice-question]');
 questions[0].querySelector('[data-choice-option]').onchange();questions[0].querySelector('[data-choice-advance]').click();
 questions[1].querySelector('[data-choice-option]').onchange();
 for(const [i,question] of questions.entries()) {
  const note=question.querySelector('[data-choice-note]');note.value=`질문 ${i}의 글`;note.dispatchEvent({type:'input'});
 }
 const button=questions[1].querySelector('[data-choice-advance]');
 assert.equal(button.textContent,'선택 보내기');assert.equal(button.checkVisibility(),true);assert.equal(button.disabled,false);
 assert.equal(button.getAttribute('aria-label'),'선택 보내기 (Ctrl+Enter)');
 const countBefore=choicePosts.length;let finishClick;choiceReply=new Promise(resolve=>finishClick=resolve);
 button.click();button.click();await flush();
 assert.equal(choicePosts.length,countBefore+1,'each Send presentation must post exactly once while busy');
 assert.deepEqual(choicePosts.at(-1).answers,[{option_id:'a',text:'질문 0의 글'},{option_id:'b',text:'질문 1의 글'}]);
 finishClick({status:200});await flush();
}
console.log('PASS choices: selected option owns one text-only note, same node/value/selection/focus moves, Next/Ctrl+Enter and IME, original text sent once, blank text omitted and uncertain notes frozen');
{
 const drawClose=()=>api.draw(designRoot,7,'running',()=>globalThis.location.pathname==='/design/7',{source:'B'});
 globalThis.location.search='?source=B';
 detail.chat.pending_choice=95;detail.chat.pending=false;
 detail.turns=[{id:95,text:'닫기 질문',answer:'고르세요',delivery:'done',decision:cardData}];
 await drawClose();
 const card=designRoot.querySelector('[data-choice="95"]'),close=card.querySelector('[data-choice-close]');
 card.querySelector('[data-choice-option]').onchange();
 const selected=card.querySelector('[data-choice-option]');
 control('design-text').value='닫은 뒤 보낼 글';control('design-text').dispatchEvent({type:'input'});
 assert.equal(control('design-text').disabled,false);
 let rereads=0;choiceReload=async()=>{rereads++;await drawClose();};
 for(const failure of [{status:503,error:'닫기 저장 실패'},new Error('닫기 연결 실패')]) {
  closeReply=failure;close.click();await flush();
  assert.equal(card.querySelector('[data-choice-error]').textContent,failure.error||failure.message);
  assert.equal(designRoot.querySelector('[data-choice="95"]'),card);assert.equal(selected.checked,true);
  assert.equal(close.disabled,false);assert.equal(rereads,0,'failed close must keep the card without a read');
 }
 let finishClose;closeReply=new Promise(resolve=>finishClose=resolve);
 close.click();close.click();await flush();
 assert.equal(closePosts.length,3,'an in-flight close must not be sent twice');
 assert.deepEqual(closePosts.at(-1),{body:{chat:7,source_turn_id:95},source:'B'});
 assert.equal(close.disabled,true);assert.equal(selected.disabled,true);
 assert.equal(card.querySelector('[data-choice-note]').disabled,true,'closing freezes the note');
 assert.equal(card.querySelector('[data-choice-status]').textContent,'결정 카드 닫는 중…');
 detail.chat.pending_choice=0;detail.turns[0].choice_closed_at='2026-10-17T00:05:00Z';
 await drawClose();
 finishClose({status:200});await flush();
 assert.equal(rereads,1);
 const closed=designRoot.querySelector('[data-choice="95"]');
 assert.deepEqual(closed.querySelectorAll('h3').map(node=>node.textContent),cardData.questions.map(q=>q.title));
 assert.equal(closed.querySelectorAll('input,textarea,button,fieldset').length,0);
 assert.equal(closed.querySelector('.design-choice-reply').textContent,'닫음');
 assert.equal(closed.querySelector('time').getAttribute('datetime'),'2026-10-17T00:05:00Z');
 assert.equal(closed.querySelector('.design-choice-meta').textContent,closed.querySelector('time').textContent+'닫음');
 assert.equal(control('design-text').disabled,false);assert.equal(control('design-attach').disabled,false);
 assert.equal(control('design-send').hidden,false);assert.equal(control('design-text').value,'닫은 뒤 보낼 글');
 assert.ok(globalThis.document.activeElement===control('design-text'),'closing must focus the unlocked composer');
 await drawClose();assert.equal(designRoot.querySelector('[data-choice="95"]').querySelectorAll('button,input,textarea').length,0);
 detail.turns[0].choice_closed_at='0001-01-01T00:00:00Z';await drawClose();
 const withoutTime=designRoot.querySelector('[data-choice="95"]');
 assert.equal(withoutTime.querySelector('time'),null);assert.equal(withoutTime.querySelector('.design-choice-meta').textContent,'닫음');
 detail.chat.pending_choice=96;detail.turns.push({id:96,text:'다른 곳에서 답할 질문',answer:'고르세요',delivery:'done',decision:cardData});await drawClose();
 closeReply={status:409,error:'카드가 더 이상 열려 있지 않습니다.'};
 choiceReload=async()=>{
  rereads++;detail.chat.pending_choice=0;detail.turns.push({id:97,kind:'answer',source_turn_id:96,text:'다른 곳의 답',delivery:'done'});await drawClose();
 };
 designRoot.querySelector('[data-choice="96"]').querySelector('[data-choice-close]').click();await flush();
 const answered=designRoot.querySelector('[data-choice="96"]');
 assert.equal(rereads,2);assert.equal(answered.querySelectorAll('button,input,textarea,[data-choice-error]').length,0);
 assert.equal(answered.querySelector('.design-choice-answer').textContent,'✓ 다른 곳의 답');
 globalThis.location.search='';
 console.log('PASS choice close: source-bound request, disabled while answer/close is in flight, failure keeps selected radio, 200 re-reads closed titles/time/status and focuses composer, 409 re-reads without error');
}
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
console.log('PASS design choices: options and Next, unchanged active composer draft, Ctrl+Enter/IME, frozen same-request retry and 409 convergence');

// User messages use the ordinary send request even with selected card answers.
{
 globalThis.location.pathname='/design/7';
 const setup=async()=>{
  designRoot.replaceChildren();composeRecords.clear();
  const room={chat:{id:7,pending_choice:100},turns:[{id:100,text:'질문',answer:'선택하세요',delivery:'done',decision:cardData}],drafts:[]},posts=[];
  let controller,response={status:200};
  const render=async()=>{await controller.draw(designRoot,7,'running',()=>true);await controller.chatIdle();await flush();};
  controller=D.create(async path=>path==='/api/design'?{chats:[room.chat]}:path==='/api/settings'?config:structuredClone(room),async(path,body)=>{
   posts.push({path,body:structuredClone(body)});
   if(response.status!==200)return response;
   assert.equal(path,'/design/send');
   room.chat.pending_choice=0;room.turns[0].choice_closed_at='2026-10-17T00:07:00Z';
   const input={id:101,text:body.text,request_id:body.request_id,delivery:'queued'};room.turns.push(input);
   return {status:200,chat:7,turn:101,input};
  },()=>{},error=>assert.fail(error.message),render,()=>{});
  await render();return {room,posts,render,controller,respond:value=>{response=value;}};
 };
 for(const kind of ['text','file']) {
  const s=await setup(),card=designRoot.querySelector('[data-choice="100"]');
  card.querySelector('[data-choice-option]').onchange();
  assert.equal(control('design-text').disabled,false);assert.equal(control('design-attach').disabled,false);
  assert.equal(control('design-text').placeholder,'글을 보내면 결정 카드가 닫힙니다');
  if(kind==='text'){control('design-text').value='고르기 전에 더 이야기해요';control('design-text').dispatchEvent({type:'input'});}
  else {const file=new Blob(['ordinary attachment'],{type:'text/plain'});file.name='ordinary.txt';control('design-file-input').onchange({target:{files:[file],value:''}});await s.controller.chatIdle();}
  await control('design-send').onclick();await s.controller.chatIdle();await flush();
  assert.deepEqual(s.posts.map(p=>p.path),['/design/send'],'message must not separately answer or close a card');
  if(kind==='text')assert.equal(s.posts[0].body.text,'고르기 전에 더 이야기해요');
  else {assert.equal(s.posts[0].body.text,'');assert.equal(s.posts[0].body.attachments[0].name,'ordinary.txt');}
  assert.equal(designRoot.querySelector('[data-choice="100"]').querySelector('.design-choice-reply').textContent,'닫음');
  assert.notEqual(control('design-text').placeholder,'글을 보내면 결정 카드가 닫힙니다');
 }
 {
  const s=await setup(),card=designRoot.querySelector('[data-choice="100"]');
  control('design-text').onkeydown({key:'Enter',ctrlKey:true,preventDefault(){}});await s.controller.chatIdle();
  assert.deepEqual(s.posts,[]);assert.equal(designRoot.querySelector('[data-choice="100"]'),card);assert.equal(s.room.chat.pending_choice,100);
  control('design-text').value='결과 모를 글';control('design-text').dispatchEvent({type:'input'});s.respond({status:503,error:'결과 미확인'});
  await control('design-send').onclick();await s.controller.chatIdle();
  const original=structuredClone(s.posts[0]),retry=designRoot.querySelector('[data-local-action]');
  assert.equal(retry.disabled,false,'pending choice must not disable result confirmation');
  s.respond({status:200});await retry.onclick();await s.controller.chatIdle();
  assert.deepEqual(s.posts,[original,original],'confirmation resends only the same ordinary message');
 }
 for(const uncertain of [false,true]) {
  const s=await setup();s.room.chat.pending_choice=0;s.room.turns=[{id:102,text:'대기 원문',delivery:'queued',edit_version:1}];await s.render();
  await designRoot.querySelector('[data-queue="102"]').querySelector('[data-queue-action="edit"]').onclick();
  control('design-text').value='대기 수정';control('design-text').dispatchEvent({type:'input'});
  if(uncertain){s.respond({status:503,error:'수정 결과 미확인'});await control('design-send').onclick();await s.controller.chatIdle();assert.equal(s.posts[0].path,'/design/queue/edit');}
  s.room.turns.push({id:100,text:'새 질문',answer:'고르세요',delivery:'done',decision:cardData});s.room.chat.pending_choice=100;await s.render();
  composerState(uncertain?'choice with uncertain edit':'choice with queue edit',false,true,true,false);
  const before=s.posts.length;await control('design-send').onclick();await s.controller.chatIdle();
  assert.equal(s.posts.length,before,'queue edit Send must remain blocked while a card waits');
  assert.equal(s.room.chat.pending_choice,100);assert.equal(control('design-text').value,'대기 수정');
 }
 designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
 console.log('PASS pending card composer: text and file send only one ordinary POST, refresh shows closed card, empty Ctrl+Enter is inert, uncertain request confirms unchanged, queue edit stays blocked');
}
composeRecords.clear();
globalThis.location.pathname='/design/7';
detail.chat.pending_choice=0;detail.chat.pending=true;
Object.assign(detail.chat,{context_model:'codex/saved',context_used:750000,context_window:1000000,context_turn:80});
detail.turns=[
 {id:80,text:'긴 사용자 글 '.repeat(100),answer:'첫 답',delivery:'done',created_at:'2026-10-17T00:00:00Z'},
 {id:81,text:'다음 글',answer:'둘째 답',delivery:'done'},
 {id:82,text:'대기 글',delivery:'queued'},
 {id:83,text:'취소한 글',delivery:'cancelled'},
 {id:84,text:'진행 글',delivery:'running'}
];
choiceReload=drawChoices;await drawChoices();
const actionReading=()=>{
 const action=control('design-action'),read=control('design-context-read');
 assert.ok(action.contains(read));assert.equal(action.getAttribute('data-used'),'75');assert.ok(action.classList.contains('warning'));
 assert.match(read.textContent,/750\.0k \/ 1M/);assert.match(read.textContent,/75%/);assert.match(read.textContent,/턴 80.*codex\/saved/);
 assert.equal(read.getAttribute('tabindex'),'0');
 for(const id of ['design-send','design-stop'])assert.equal(control(id).getAttribute('aria-describedby'),'design-context-read');
};
actionReading();
assert.ok(control('design-attach').querySelector('svg[data-icon="plus"]'));
assert.doesNotMatch(control('design-attach').textContent,/\+/);
assert.equal(control('design-attach').getAttribute('aria-label'),'파일 첨부');
assert.equal(control('design-text').getAttribute('rows'),'1');
const userRow=designRoot.querySelector('[data-message="80:user"]'),queue=userRow.querySelector('.design-queue');
assert.equal(userRow.querySelector('.design-user-row').querySelector('time'),null);
const clock=queue.querySelector('time');
assert.equal(clock.tagName,'time');assert.match(clock.textContent,/^\d\d:\d\d$/);
const userBubble=userRow.querySelector('.design-bubble');
assert.ok(userBubble.children.indexOf(queue)>userBubble.children.indexOf(userRow.querySelector('.design-user-row')));
for(const id of [80,81]){const answer=designRoot.querySelector(`[data-message="${id}:answer"]`);assert.ok(answer.querySelector('.assistant-photo svg'));assert.equal(answer.querySelectorAll('.design-bubble').length,1);}
for(const id of [82,84])assert.equal(designRoot.querySelector(`[data-message="${id}:answer"]`).querySelector('.design-bubble'),null);
assert.equal(control('design-edit-cancel').hidden,true);
composerState('running with empty draft',true,true,false,false);
assert.equal(control('design-stop').getAttribute('aria-label'),'중지');assert.equal(control('design-stop').getAttribute('data-tip'),'중지');
assert.equal(designRoot.querySelectorAll('#design-stop').length,1);
control('design-send').onclick();await flush();assert.deepEqual(composerPosts,[],'even a direct empty Send invocation must not stop');
const input=control('design-text');
await designRoot.querySelector('[data-queue="82"]').querySelector('[data-queue-action="edit"]').onclick();
assert.equal(control('design-edit-cancel').hidden,false);
control('design-edit-cancel').onclick();assert.equal(input.value,'대기 글');assert.equal(control('design-edit-cancel').hidden,true);
input.value='   ';input.oninput();composerState('running with whitespace draft',true,true,false,false);
const file=new Blob(['첨부'],{type:'text/plain'});file.name='note.txt';
control('design-file-input').onchange({target:{files:[file],value:''}});await flush();
assert.match(control('design-files').textContent,/note.txt/);composerState('running with attachment',false,false,true,false);
const keptFiles=composeRecords.get('7:files'),fileWrites=composeWrites.filter(key=>key==='7:files').length;
assert.equal(keptFiles.files[0].name,'note.txt');
input.value='다시 저장';input.dispatchEvent({type:'input'});await flush();
assert.equal(composeRecords.get('7:files'),keptFiles,'a text-only save replaced the unchanged attachment record');
assert.equal(composeWrites.filter(key=>key==='7:files').length,fileWrites,'a text-only save wrote the attachment key');
input.value='';input.dispatchEvent({type:'input'});await flush();
control('design-files').querySelector('[data-remove-file]').onclick();assert.equal(control('design-send').hidden,true);assert.equal(control('design-stop').hidden,false);
input.value='추가 지시';input.oninput();composerState('running with text',false,false,true,false);assert.equal(control('design-send').getAttribute('aria-label'),'보내기 (Ctrl+Enter)');actionReading();
const escape={type:'keydown',bubbles:true,key:'Escape',timeStamp:100,preventDefault(){this.defaultPrevented=true;}};
input.dispatchEvent(escape);assert.equal(escape.defaultPrevented,true);
composerState('first Escape highlight',true,false,false,false);
assert.equal(control('design-stop-status').textContent,'한 번 더 누르면 중지');
input.value='';input.oninput();assert.equal(control('design-send').hidden,true);assert.equal(control('design-stop').hidden,false);
input.value='추가 지시';input.oninput();
let finishSend;composerReply=new Promise(resolve=>finishSend=resolve);
const sending=control('design-send').onclick();await flush();assert.equal(composerPosts.at(-1).path,'/design/send');assert.equal(composerPosts.at(-1).body.mode,'queue');
input.value='전송 중 다음 작성';input.oninput();
actionReading();composerState('send in flight with draft',false,true,true,true);
finishSend({status:503,error:'결과 확인 필요'});await sending;await flush();
input.value='';input.oninput();composerState('uncertain send without draft',false,true,true,false);
composerReply={status:400,error:'전송 거절'};
await designRoot.querySelector('[data-local-action]').onclick();await flush();assert.deepEqual(composerPosts.at(-1),composerPosts.at(-2),'retry must keep its send intent');
input.value='';input.dispatchEvent({type:'input'});
assert.equal(control('design-send').hidden,true);assert.equal(control('design-stop').hidden,false);
let finishStop;composerReply=new Promise(resolve=>finishStop=resolve);
const beforeStop=composerPosts.length;
const stopping=control('design-stop').onclick();await flush();
assert.equal(composerPosts.length,beforeStop+1);
assert.deepEqual(composerPosts.at(-1),{path:'/design/stop',body:{chat:7,turn:84}});
const cleanupState=()=>{
 composerState('cleanup with empty draft',true,true,false,true);
 assert.equal(control('design-stop').getAttribute('aria-label'),'생성 정리 중');assert.equal(control('design-stop').getAttribute('data-tip'),'생성 정리 중');
 assert.equal(control('design-stop').getAttribute('aria-busy'),'true');
};
cleanupState();actionReading();
const stopCount=composerPosts.length;
await control('design-stop').onclick();await control('design-send').onclick();assert.equal(composerPosts.length,stopCount,'cleanup must not issue another request');
detail.turns.at(-1).error='사용자 정지';detail.chat.pending=false;detail.chat.stopping=true;detail.chat.queue_paused=true;
finishStop({status:200});await stopping;await flush();
cleanupState();
await control('design-stop').onclick();await control('design-send').onclick();assert.equal(composerPosts.length,stopCount);
input.value='정리 중 작성';input.oninput();composerState('cleanup with draft',false,true,true,true);
assert.equal(control('design-send').getAttribute('aria-label'),'보내기 (Ctrl+Enter)');
await control('design-send').onclick();assert.equal(composerPosts.length,stopCount);
input.value='';input.oninput();
detail.chat.stopping=false;await drawChoices();
composerState('paused idle with empty draft',false,true,true,false);actionReading();
const passive=control('design-context-read'),beforePassive=composerPosts.length;passive.focus();assert.equal(globalThis.document.activeElement,passive);passive.click();await flush();assert.equal(composerPosts.length,beforePassive);
detail.chat.queue_paused=false;await drawChoices();
composerState('idle with empty draft',false,true,true,false);
const beforeEmpty=composerPosts.length;control('design-send').click();await flush();assert.equal(composerPosts.length,beforeEmpty,'disabled idle Send must not request');
input.value='끝난 뒤 작성';input.oninput();composerState('idle with text',false,false,true,false);
input.value='';input.oninput();
control('design-file-input').onchange({target:{files:[file],value:''}});await flush();composerState('idle with attachment',false,false,true,false);
control('design-files').querySelector('[data-remove-file]').onclick();await flush();
for(const draft of ['', '계속 작성']) {
 detail.chat.pending=true;detail.turns.at(-1).error='';detail.turns.at(-1).answer='';detail.turns.at(-1).delivery='running';await drawChoices();
 if(draft){input.value=draft;input.oninput();input.dispatchEvent({type:'keydown',bubbles:true,key:'Escape',timeStamp:300,preventDefault(){this.defaultPrevented=true;}});}
 const stop=control('design-stop');stop.focus();assert.equal(globalThis.document.activeElement,stop);
 detail.turns.at(-1).answer='끝난 답';detail.turns.at(-1).delivery='done';detail.chat.pending=false;await drawChoices();
 composerState(draft?'finished with draft':'finished empty',false,!draft,true,false);
 assert.equal(globalThis.document.activeElement,control(draft?'design-send':'design-text'),'completion focus must land on an enabled control');
 input.value='';input.oninput();
}
detail.chat.queue_paused=false;detail.chat.pending_choice=81;await drawChoices();assert.equal(control('design-text').placeholder,'글을 보내면 결정 카드가 닫힙니다');actionReading();
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
console.log('PASS composer: attachment label, one-row textarea, bubble time, one shared profile per answer; exclusive Send/Stop for empty/whitespace/attachment/text/retry, Stop name and tip, sole Stop POST, disabled cleanup before and after reply, draft during cleanup, paused/idle actions and choice placeholder');

{
 globalThis.location.pathname='/design/7';
 detail.chat.pending_choice=0;detail.chat.pending=false;detail.turns=[];
 detail.chat.model={provider:'codex',model:'saved',effort:'high',context_tokens:1000000};
 Object.assign(detail.chat,{context_model:'codex/saved',context_used:116600,context_window:1000000,context_turn:80});
 config.models.codex[0].context_tokens=2000000;
 await drawChoices();
 const bar=()=>control('design-model'),contextMenu=()=>designRoot.querySelector('.design-menu-context');
 const explanation=()=>contextMenu().querySelector('.context-note').textContent;
 const context=(text,percent,used,tone='')=>{
  const node=bar(),action=control('design-action'),read=control('design-context-read');
  for(const gauge of [node,action]){assert.equal(gauge.classList.contains('warning'),tone==='warning');assert.equal(gauge.classList.contains('critical'),tone==='critical');assert.equal(gauge.getAttribute('data-used'),used);assert.equal(gauge.style.getPropertyValue('--used'),used);}
  assert.ok(read.textContent.includes(text));if(percent)assert.ok(read.textContent.includes(percent));assert.ok(read.textContent.includes(explanation()));
  assert.equal(contextMenu().querySelector('.context-label').textContent,'컨텍스트');
  assert.equal(contextMenu().querySelector('.context-value').textContent,text);
  assert.equal(contextMenu().querySelector('.context-percent').textContent,percent);
  assert.equal(node.dataset.tip,node.getAttribute('aria-label'));
  assert.equal(node.getAttribute('data-used'),used);assert.equal(node.style.getPropertyValue('--used'),used);
  const m=node.designModel;
  assert.equal(node.getAttribute('aria-label'),`모델 ${m.provider}/${m.model} · 추론 ${m.effort||'선택 없음'} · 컨텍스트 ${text}${percent?' · '+percent:''}`);
 };
 context('116.6k / 1M','12%','12');
 assert.equal(explanation(),'마지막 완료 요청 · 턴 80 · codex/saved');
 assert.doesNotMatch(explanation(),/다음 요청에서 확인/);
 bar().focus();const button=bar(),valueNode=contextMenu().querySelector('.context-value'),face=bar().querySelector('span');
 const action=control('design-action'),read=control('design-context-read'),writes=[],set=button.setAttribute,setStyle=button.style.setProperty,actionSet=action.setAttribute,actionStyle=action.style.setProperty;
 action.setAttribute=function(...args){writes.push(args);return actionSet.apply(this,args);};
 action.style.setProperty=function(...args){writes.push(args);return actionStyle.apply(this,args);};
 const readText=read.textContent,descriptor=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(read),'textContent');let readWrites=0;
 Object.defineProperty(read,'textContent',{configurable:true,get(){return descriptor.get.call(this);},set(value){readWrites++;descriptor.set.call(this,value);}});
 button.setAttribute=function(...args){writes.push(args);return set.apply(this,args);};
 button.style.setProperty=function(...args){writes.push(args);return setStyle.apply(this,args);};
 await drawChoices();
 button.setAttribute=set;button.style.setProperty=setStyle;action.setAttribute=actionSet;action.style.setProperty=actionStyle;
 assert.equal(control('design-action'),action);assert.equal(control('design-context-read'),read);assert.equal(read.textContent,readText);assert.equal(readWrites,0,'unchanged context rewrote the reading node');delete read.textContent;
 assert.equal(bar(),button);assert.equal(bar().querySelector('span'),face);assert.equal(contextMenu().querySelector('.context-value'),valueNode);assert.equal(globalThis.document.activeElement,bar());
 assert.equal(writes.filter(([key])=>['data-used','--used','aria-label','data-tip'].includes(key)).length,0,'unchanged context rewrote the model gauge or accessible description');
 for(const [used,text,percent,fill,tone] of [
  [900000,'900.0k / 1M','90%','90','critical'],
  [740000,'740.0k / 1M','74%','74',''],
  [750000,'750.0k / 1M','75%','75','warning'],
  [1200000,'1.2M / 1M','120%','100','critical']
 ]){
  detail.chat.context_used=used;await drawChoices();context(text,percent,fill,tone);
 }
 await pickDesign('claude:opus');
 context('1.2M / 1M','120%','100','critical');
 assert.equal(explanation(),'선택 모델 컨텍스트: 다음 요청에서 확인 · 마지막 완료 요청 · 턴 80 · codex/saved');
 detail.chat.context_model='';detail.chat.model={provider:'codex',model:'saved',effort:'high',context_tokens:1000000};
 await drawChoices();context('— / 1M','','0');assert.equal(explanation(),'측정값 없음');
 detail.chat.model.context_tokens=0;
 await drawChoices();context('— / 2M','','0');
 config.models.codex[0].context_tokens=0;
 await drawChoices();context('측정값 없음','','0');
 Object.assign(detail.chat,{context_model:'codex/saved',context_used:116600,context_window:0});
 await drawChoices();context('116.6k / 창 크기 미확인','','0');
 detail.chat.model.effort='';await drawChoices();
 assert.equal(control('design-model').textContent,'saved','an empty effort must not add a separator or placeholder');
 assert.equal(control('design-model').getAttribute('aria-label'),'모델 codex/saved · 추론 선택 없음 · 컨텍스트 116.6k / 창 크기 미확인');
 config.design_model={provider:'codex',model:'saved',effort:'high',context_tokens:1000000};
 globalThis.location.pathname='/design';
 await api.draw(designRoot,0,'running',()=>globalThis.location.pathname==='/design');await flush();
 context('— / 1M','','0');
 globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
 console.log('PASS model context: menu value/ratio/explanation and button gauge/access name, unchanged nodes and attributes plus focus retained, 74/75/90/120% tones and capped fill, changed-model tip, room/catalog/unknown windows and new chat');
}
