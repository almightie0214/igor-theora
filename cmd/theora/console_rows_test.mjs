// The shipped controller receives the same JSON frames as EventSource.
import assert from 'node:assert/strict';
process.argv[2]='rows';
const F=await import('./console_project_route_test.mjs');
const {run,flush,move,$,document,requests,rows,projects,baseFor,timers,apiOverrides}=F;
const frame=(type,data)=>run(`events.handlers.${type}({data:${JSON.stringify(JSON.stringify(data))}})`);
const tables=(names,project='A')=>frame('tables',{project,tables:names});
const delta=(project,tasks,extra={})=>frame('rows',{project,tasks,goal_tasks:tasks,...extra});
await flush();
assert.ok($('board'));
assert.ok(!requests.some(p=>p.startsWith('/api/snapshot')||p.startsWith('/api/project-board')),'base must be the board read');
const before=requests.length;
const untouched=document.querySelector('tr[data-task="B/g/t"]');
await delta('A',[{...rows[0],title:'Pushed Alpha',status:'running'}],{counts:{ready:0,blocked:0,running:1,pending:0,done:1}});await flush();
assert.equal(requests.length,before);assert.match($('content').textContent,/Pushed Alpha/);
assert.equal(document.querySelector('[data-count="running"] strong').textContent,'1');
assert.equal(document.querySelector('tr[data-task="B/g/t"]'),untouched);
await delta('B',[{...rows[1],title:'Pushed Beta'}]);await flush();
assert.equal(requests.length,before);assert.match($('content').textContent,/Pushed Beta/);
console.log('PASS base/rows: no board GET, one row and counts, untouched DOM and external source isolation');

await run('openTask("A/g/t")');await flush();
const log={project:'A',goal:'g',task:'t',runs:[{run:12,header:'run 12 g/t/a1/implement-r1 [running]',open:true,events:[{seq:7,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'push log line'}]}],after:99};
let n=requests.length;await frame('log',log);await flush();
assert.equal(requests.length,n);assert.match($('detail-log').textContent,/push log line/);assert.equal(run('state.after'),7,'cursor must follow this Task, not global after');
await frame('log',log);await frame('log',{...log,project:'B'});assert.equal($('detail-log').querySelectorAll('.event').length,1,'duplicate or foreign log frame was appended');
const next=baseFor('A');next.snapshot.tasks[0].title='Reconnected Alpha';next.snapshot.goal_tasks[0].title='Reconnected Alpha';
n=requests.length;await frame('base',{sources:[next]});await flush();
assert.match($('content').textContent,/Reconnected Alpha/);
assert.equal(requests.slice(n).filter(p=>p.startsWith('/api/log/')).length,1);assert.ok(requests.slice(n).some(p=>p.includes('&after=7')));
assert.ok(!requests.slice(n).some(p=>p.startsWith('/api/project-board')||p.startsWith('/api/snapshot')));
$('raw').onclick();await flush();n=requests.length;
await frame('log',log);assert.equal(requests.length,n);assert.equal($('detail-log').textContent,'raw A');
await tables(['events']);await flush();assert.deepEqual(requests.slice(n),['/log/g/t?project=A']);assert.equal($('detail-log').textContent,'raw A');
console.log('PASS log: append without GET; source isolation; base reads once after the Task cursor; raw remains separate');

await move('/tasks');n=requests.length;await tables(['design_turns']);await tables(['model_usage']);await flush();assert.equal(requests.length,n);
await move('/design/1');n=requests.length;await tables(['design_turns']);await flush();assert.deepEqual(requests.slice(n),['/api/design']);
const usage={total:{uncached:0,input:0,output:0,runs:0},rows:[]};apiOverrides.set('/api/usage',usage);await move('/usage');n=requests.length;await tables(['model_usage']);await flush();assert.deepEqual(requests.slice(n),['/api/usage?by=goal']);
let release;apiOverrides.set('/api/usage',new Promise(resolve=>release=resolve));n=requests.length;
const firstRead=tables(['runs']);await flush();const secondRead=tables(['model_usage']),thirdRead=tables(['judge_usage']);await flush();
assert.equal(requests.length,n+1,'overlapping panel reads must share their first round');
apiOverrides.set('/api/usage',usage);release(usage);await Promise.all([firstRead,secondRead,thirdRead]);await flush();assert.equal(requests.length,n+2,'queued table changes require exactly one later read');
apiOverrides.set('/api/compare',{compares:[]});await move('/compare');n=requests.length;await tables(['runs']);await flush();assert.deepEqual(requests.slice(n),['/api/compare']);
console.log('PASS fixed table scopes: only visible design, usage and compare panels read; never board/snapshot');

const settings={accounts:[],roles:{},models:{},credits:{},revision:'1'};
apiOverrides.set('/api/settings',settings);apiOverrides.set('/api/settings/models',{});apiOverrides.set('/api/settings/budget',{error:'isolated'});
await move('/settings/accounts');await flush();
for(const success of [true,false]) {
 run('state.loginPending={provider:"codex",keys:[],error:"null"}');
 settings.accounts=success?[{provider:'codex',key:'codex',rank:1,state:'active',connected:true}]:[];
 settings.login_error=success?null:{provider:'codex',message:'fixture login denied',at:'2026-10-17T00:00:00Z'};
 n=requests.length;await tables(['login']);await flush();
 assert.equal(requests.slice(n).filter(p=>p==='/api/settings').length,1);assert.equal(run('state.loginPending'),null);
 assert.ok(!requests.slice(n).some(p=>p.startsWith('/api/project-board')));
 if(!success)assert.match($('content').textContent,/fixture login denied/);
}
console.log('PASS login: account panel and pending login finish on both success and failure');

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
await frame('rows',{project:'A',engine:{...engine,ui_pid:10001}});
await frame('rows',{project:'A',engine:{...engine,ui_pid:10002}});
assert.equal(run('rowReloads'),1,'a changed UI pid in rows reloads exactly once');
console.log('PASS UI revision: rows reload once without polling');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped console assets, isolated VM DOM/API frames; layout not tested`);

// Exercise the shipped design controller, through the shipped /events dispatcher.
// It owns a separate deterministic DOM so the board fixture remains unchanged.
const {readFile}=await import('node:fs/promises');
const {root:designRoot,timers:designTimers}=await import('./rows_dom.mjs');
globalThis.rowsViews=F.V;
const designCode=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.rowsViews;');
const D=await import('data:text/javascript;base64,'+Buffer.from(designCode).toString('base64'));
const detail={chat:{id:7,pending:true,model:{provider:'codex',model:'outside',effort:'high',service_tier:'priority',context_tokens:200}},turns:[{id:70,text:'question',delivery:'running',run_id:700,model:{provider:'codex',model:'earlier',effort:'low',context_tokens:200},created_at:'2026-10-17T00:00:00Z'}]};
const five=['low','medium','high','xhigh','max'];
const config={roles:{reviewer:[{provider:'codex',model:'fixture',effort:'high'}],implementer:[{provider:'claude',model:'opus',effort:'ultra'}]},models_shown:['codex:saved','claude:unknown-cap','claude:opus','claude:disabled'],models:{codex:[{id:'saved',reasoning_efforts:['high'],service_tiers:[{id:'priority',name:'Fast'}]}],claude:[{id:'unknown-cap'},{id:'opus',reasoning_efforts:five,service_tiers:[]},{id:'disabled',reasoning_efforts:[],service_tiers:[]}],xai:[]}};
const designReads=[],modelPosts=[];let fetchedRuns=[],delayRead=null,designValid=true;
const api=D.create(async path=>{
 designReads.push(path);
 if(path==='/api/design')return {chats:[detail.chat]};
 if(path==='/api/design/7')return structuredClone(detail);
 if(path==='/api/assistant')return {...structuredClone(detail),assistant:true,turns:[]};
 if(path==='/api/settings')return config;
 if(path==='/api/settings/models')assert.fail('chat queried live models');
 if(path.startsWith('/api/log/'))return delayRead?await delayRead:fetchedRuns;
 throw Error('unexpected design read '+path);
},async(path,body)=>{assert.equal(path,'/design/model');assert.equal(body.chat,7);modelPosts.push(structuredClone(body));detail.chat.model=structuredClone(body.model);return {model:detail.chat.model};},()=>{},error=>assert.fail(error.message),()=>{},run('drawLogRun'));
await move('/design/7');
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
Object.assign(run('design'),{log:api.log,refreshLogs:api.refreshLogs});
assert.equal(designReads.filter(p=>p==='/api/settings').length,1);
const modelButton=globalThis.document.getElementById('design-model');modelButton.onclick();
assert.deepEqual(designRoot.querySelectorAll('#design-model-list [role=option]').map(n=>n.dataset.value),['codex:outside','codex:saved','claude:disabled','claude:opus','claude:unknown-cap']);
assert.match(modelButton.textContent,/outside/); // Current out-of-list value remains visible.
assert.equal(modelButton.designModel.service_tier,'priority');assert.equal(globalThis.document.getElementById('design-fast').hidden,true);
designRoot.querySelectorAll('#design-model-list [role=option]').find(n=>n.dataset.value==='claude:unknown-cap').onclick();
assert.equal(modelButton.designModel.effort,'high','unconfirmed capabilities cleared the chosen effort');
assert.match(globalThis.document.getElementById('design-effort-note').textContent,/지원 미확인/);
const control=id=>globalThis.document.getElementById(id);
const pickDesign=async value=>{control('design-model').onclick();designRoot.querySelectorAll('#design-model-list [role=option]').find(n=>n.dataset.value===value).onclick();await flush();};
const fastShown=shown=>{for(const id of ['design-fast','design-fast-state','design-fast-note'])assert.equal(control(id).hidden,!shown,id);};
fastShown(false);assert.equal(control('design-effort-ticks').children.length,1);
await pickDesign('claude:opus');
assert.equal(modelPosts.at(-1).model.effort,'ultra');assert.match(control('design-effort-note').textContent,/ultra · 지원 목록에 없음/);
assert.equal(control('design-reasoning').disabled,false);assert.equal(control('design-reasoning').max,'4');
assert.deepEqual(control('design-effort-ticks').children.map(n=>n.getAttribute('label')),five);fastShown(false);
control('design-reasoning').value='4';control('design-reasoning').oninput();await flush();
assert.equal(modelPosts.at(-1).model.effort,'max');
await pickDesign('codex:saved');fastShown(true);
await pickDesign('claude:disabled');
assert.equal(modelPosts.at(-1).model.effort,'high','empty capability list cleared effort in /design/model');
assert.equal(control('design-reasoning').disabled,true);assert.match(control('design-effort-note').textContent,/high · 강도 미지원/);fastShown(false);
console.log('PASS design capabilities: five Claude levels, Codex-only confirmed Fast, unknown/empty current value, outside saved effort preserved then slider changes it; /design/model bodies retain nonempty effort');
const designLine=(seq,text,open=true)=>({run:700,header:`run 700 theora-designer/designer/a1/design-r1 [${open?'running':'succeeded'}]`,open,events:text?[{seq,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text}]:[]});
const designFrame=runs=>({project:'A',goal:'theora-designer',task:'designer',runs,after:999});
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
// Same-chat table redraw does not read logs. A new base fills only its cursor gap.
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
assert.equal(designReads.filter(p=>p.includes('?run=')).length,1,'ordinary panel redraw re-read a loaded log');
assert.equal(designReads.filter(p=>p==='/api/settings').length,1,'chat refresh re-read settings');
assert.equal(designReads.filter(p=>p==='/api/settings/models').length,0);
fetchedRuns=[designLine(3,'gap after reconnect')];dn=designReads.length;
await frame('base',{sources:[baseFor('A')]});await flush();
assert.deepEqual(designReads.slice(dn),['/api/log/theora-designer/designer?run=700&after=2']);
assert.match(designRoot.textContent,/gap after reconnect/);
// Push arriving during a gap GET is serialized after that GET, never overwritten.
let finishGap;delayRead=new Promise(resolve=>finishGap=resolve);
const gap=api.refreshLogs();await flush();
const pendingPush=frame('log',designFrame([designLine(5,'push during read')]));await flush();
finishGap([designLine(4,'delayed gap')]);await Promise.all([gap,pendingPush]);await flush();delayRead=null;
assert.match(designRoot.textContent,/delayed gap/);assert.match(designRoot.textContent,/push during read/);
await frame('log',designFrame([designLine(5,'',false)]));await flush();
assert.equal(designRoot.querySelector('section').className.includes('run-open'),false,'run close header was lost');
await api.refreshLogs();assert.ok(designReads.at(-1).endsWith('&after=5'));
// A terminal-triggered detail GET invalidates the old draw serial, not the live run.
designValid=false;dn=designReads.length;
await frame('log',designFrame([designLine(6,'push during detail refresh')]));await flush();
assert.match(designRoot.textContent,/push during detail refresh/);assert.equal(designReads.length,dn);
designValid=true;
await api.refreshLogs();assert.ok(designReads.at(-1).endsWith('&after=6'));
await move('/tasks');dn=designReads.length;await frame('log',designFrame([designLine(7,'hidden design')]));await flush();
assert.doesNotMatch(designRoot.textContent,/hidden design/);assert.equal(designReads.length,dn);
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
assert.equal(designTimers.size,0);
// A base must queue a fresh cursor read even while the initial GET is in flight.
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
await move('/tasks');globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
assert.equal(designTimers.size,0);
console.log('PASS delayed initial GET then base: fresh read uses the applied run cursor and fills the gap');
console.log('PASS design log push: append/dedup, source/run/visibility isolation, run close, base cursor gap and in-flight ordering; zero 2s polling timers');
globalThis.location.pathname='/assistant';
await api.draw(designRoot,7,'running',()=>globalThis.location.pathname==='/assistant',true);await flush();
assert.ok(designRoot.querySelector('.assistant-layout'));
await pickDesign('claude:opus');fastShown(false);
assert.deepEqual(control('design-effort-ticks').children.map(n=>n.getAttribute('label')),five);
assert.equal(modelPosts.at(-1).model.effort,'ultra');assert.match(control('design-effort-note').textContent,/ultra · 지원 목록에 없음/);assert.equal(control('design-reasoning').disabled,false);
control('design-reasoning').value='0';control('design-reasoning').oninput();await flush();assert.equal(modelPosts.at(-1).model.effort,'low');
await pickDesign('codex:saved');fastShown(true);
await pickDesign('claude:unknown-cap');fastShown(false);assert.equal(control('design-effort-ticks').children.length,1);assert.match(control('design-effort-note').textContent,/high · 지원 미확인/);
await pickDesign('claude:disabled');assert.equal(modelPosts.at(-1).model.effort,'high');assert.match(control('design-effort-note').textContent,/강도 미지원/);
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
console.log('PASS assistant capabilities: five Claude levels/Fast hidden, confirmed Codex Fast, unknown current only, outside saved effort preserved and slider enabled, empty-list /design/model retains effort');
