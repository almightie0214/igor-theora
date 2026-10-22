// The shipped controller receives the same JSON frames as EventSource.
import assert from 'node:assert/strict';
process.argv[2]='rows';
const F=await import('./console_project_route_test.mjs');
const {run,flush,move,$,document,requests,rows,projects,baseFor:fixtureBase,timers,apiOverrides}=F;
let providerRows=[{id:'codex',name:'Codex',login:true,key:false,connected:true},{id:'claude',name:'Claude',login:true,key:true,connected:true},{id:'xai',name:'xAI',login:true,key:false,connected:true},{id:'coral',name:'Coral',login:false,key:true,connected:true}];
const baseFor=id=>{const base=fixtureBase(id);if(id==='A')base.snapshot.providers=providerRows;return base;};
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
// Reading earlier lines keeps its place while newer ones arrive; the bottom still follows.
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
// A long run heading keeps its whole model name and its rows still open their body.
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
// A replaced log leaves no discarded heading under observation.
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

await move('/tasks');n=requests.length;await tables(['design_turns']);await tables(['model_usage']);await flush();assert.equal(requests.length,n);
await move('/design/1');n=requests.length;await tables(['design_turns']);await flush();assert.deepEqual(requests.slice(n),['/api/design']);
const usage={total:{uncached:0,input:0,output:0,runs:0},rows:[]};apiOverrides.set('/api/usage',usage);await move('/usage');n=requests.length;await tables(['model_usage']);await flush();assert.deepEqual(requests.slice(n),['/api/usage?by=goal']);
let release;apiOverrides.set('/api/usage',new Promise(resolve=>release=resolve));n=requests.length;
const firstRead=tables(['runs']);await flush();const secondRead=tables(['model_usage']),thirdRead=tables(['judge_usage']);await flush();
assert.equal(requests.length,n+1,'overlapping panel reads must share their first round');
apiOverrides.set('/api/usage',usage);release(usage);await Promise.all([firstRead,secondRead,thirdRead]);await flush();assert.equal(requests.length,n+2,'queued table changes require exactly one later read');
apiOverrides.set('/api/compare',{compares:[]});await move('/compare');n=requests.length;await tables(['runs']);await flush();assert.deepEqual(requests.slice(n),['/api/compare']);
console.log('PASS fixed table scopes: only visible design, usage and compare panels read; never board/snapshot');

const settings={accounts:[],roles:{},models:{},credits:{},telegram:{},retro:{},revision:'1'};
apiOverrides.set('/api/settings',settings);apiOverrides.set('/api/settings/models',{});apiOverrides.set('/api/settings/budget',{error:'isolated'});apiOverrides.set('/api/settings/cache',{days:7,since:null,rows:[]});
n=requests.length;await move('/settings/accounts');await flush();
assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/settings')),['/api/settings?profiles=1']);
for(const success of [true,false]) {
 run('state.loginPending={provider:"codex",keys:[],error:"null"}');
 settings.accounts=success?[{provider:'codex',key:'codex',rank:1,state:'active',connected:true}]:[];
 settings.login_error=success?null:{provider:'codex',message:'fixture login denied',at:'2026-10-17T00:00:00Z'};
 n=requests.length;await tables(['login']);await flush();
 assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/settings')),['/api/settings?profiles=1']);assert.equal(run('state.loginPending'),null);
 assert.ok(!requests.slice(n).some(p=>p.startsWith('/api/project-board')));
 if(!success)assert.match($('content').textContent,/fixture login denied/);
}
await move('/settings/notify');n=requests.length;await run('view(state.serial)');await flush();
assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/settings')),['/api/settings']);
await move('/tasks');run('state.loginPending={provider:"codex",keys:[],error:"null"}');settings.accounts=[{provider:'codex',key:'codex',rank:1,state:'active',connected:true}];settings.login_error=null;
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
await frame('rows',{project:'A',engine:{...engine,ui_revision:'engine-only'}});
assert.equal(run('rowReloads'),0,'binary revision changes must not reload identical console files');
await frame('rows',{project:'A',engine:{...engine,ui_style:'style-b'}});
const links=document.querySelectorAll('link[rel="stylesheet"]');
assert.equal(links.length,2,'keep the old stylesheet until the new one loads');
assert.equal(links[1].href,'http://fixture.invalid/static/console.css?v=style-b');
await frame('rows',{project:'A',engine:{...engine,ui_style:'style-b'}});
assert.equal(document.querySelectorAll('link[rel="stylesheet"]').length,2,'same style must not insert twice');
assert.equal(run('rowReloads'),0);
links[1].onload();assert.deepEqual(document.querySelectorAll('link[rel="stylesheet"]'),[links[1]]);
await frame('rows',{project:'A',engine:{...engine,ui_page:'page-b'}});
await frame('rows',{project:'A',engine:{...engine,ui_page:'page-b'}});
assert.equal(run('rowReloads'),1,'a changed page in rows reloads exactly once');
console.log('PASS UI hashes: revision ignored, CSS loads before old link removal without reload, page rows reload once');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped console assets, isolated VM DOM/API frames; layout not tested`);

providerRows=[{id:'orca',name:'Orca',login:false,key:true,connected:true},...providerRows];
await frame('rows',{project:'A',providers:providerRows});await flush();
// Exercise the shipped design controller, through the shipped /events dispatcher.
// It owns a separate deterministic DOM so the board fixture remains unchanged.
const {readFile}=await import('node:fs/promises');
const {root:designRoot,timers:designTimers,composeRecords,composeWrites}=await import('./rows_dom.mjs');
globalThis.rowsViews=F.V;
const designCode=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.rowsViews;');
const D=await import('data:text/javascript;base64,'+Buffer.from(designCode).toString('base64'));
const detail={chat:{id:7,pending:true,model:{provider:'codex',model:'outside',effort:'high',service_tier:'priority',context_tokens:200}},turns:[{id:70,text:'question',delivery:'running',run_id:700,model:{provider:'codex',model:'earlier',effort:'low',context_tokens:200},created_at:'2026-10-17T00:00:00Z'}]};
const five=['low','medium','high','xhigh','max'];
const config={roles:{reviewer:[{provider:'codex',model:'fixture',effort:'high'}],implementer:[{provider:'claude',model:'opus',effort:'ultra'}]},models_shown:['codex:saved','claude:unknown-cap','claude:opus','claude:disabled'],models:{orca:[{id:'ocean'}],codex:[{id:'saved',reasoning_efforts:['high'],service_tiers:[{id:'priority',name:'Fast'}]}],claude:[{id:'unknown-cap'},{id:'opus',reasoning_efforts:five,service_tiers:[]},{id:'disabled',reasoning_efforts:[],service_tiers:[]}],xai:[{id:'grok',reasoning_efforts:['low','medium','high','xhigh'],service_tiers:[]}]}};
const designReads=[],modelPosts=[],choicePosts=[],composerPosts=[];let fetchedRuns=[],delayRead=null,designValid=true,choiceReply={status:200},choiceReload=()=>{},composerReply={status:503,error:'결과 확인 필요'};
// drawLogRun builds rows in the console fixture realm, which has no fixture height,
// so size each row as one fixture line here.
const consoleDraw=run('drawLogRun');
const fitRow=node=>{if(!Number.isFinite(node.height))Object.defineProperty(node,'height',{value:20,configurable:true});};
const drawRows=(section,entry,key)=>{const after=consoleDraw(section,entry,key);for(const node of section.children){fitRow(node);for(const child of node.children)fitRow(child);}return after;};
const api=D.create(async path=>{
 designReads.push(path);
 if(path==='/api/design')return {chats:[detail.chat]};
 if(path==='/api/design/7')return structuredClone(detail);
 if(path==='/api/settings')return config;
 if(path==='/api/settings/models')assert.fail('chat queried live models');
 if(path.startsWith('/api/log/'))return delayRead?await delayRead:fetchedRuns;
 throw Error('unexpected design read '+path);
},async(path,body)=>{if(['/design/stop','/design/send'].includes(path)){composerPosts.push({path,body:structuredClone(body)});return await composerReply;}if(path==='/design/choice/answer'){choicePosts.push(structuredClone(body));return await choiceReply;}assert.equal(path,'/design/model');assert.equal(body.chat,7);modelPosts.push(structuredClone(body));detail.chat.model=structuredClone(body.model);return {model:detail.chat.model};},()=>{},error=>assert.fail(error.message),()=>choiceReload(),drawRows);
await move('/design/7');
await api.draw(designRoot,7,'running',()=>designValid&&globalThis.location.pathname==='/design/7');await flush();
Object.assign(run('design'),{log:api.log,refreshLogs:api.refreshLogs});
assert.equal(designReads.filter(p=>p==='/api/settings').length,1);
const modelButton=globalThis.document.getElementById('design-model');modelButton.onclick();
const designOptions=()=>designRoot.querySelector('#design-model-list').querySelectorAll('[role=option]');
assert.deepEqual(designOptions().map(n=>n.dataset.value),['orca:ocean','codex:outside','codex:saved','claude:disabled','claude:opus','claude:unknown-cap','xai:grok']);
// Each provider is a group head, so an option carries only its model id (UI 표준 §5.10).
const first=designOptions()[0];
assert.equal(first.textContent,'ocean');
assert.equal(first.parentElement.getAttribute('aria-label'),'Orca');
console.log('PASS design provider registry: Orca model appears in snapshot order');
assert.equal(modelButton.textContent,'outside');assert.equal(modelButton.title,'codex / outside'); // Current out-of-list value remains visible.
assert.equal(modelButton.designModel.service_tier,'priority');assert.equal(globalThis.document.getElementById('design-fast').hidden,true);
designRoot.querySelector('#design-model-list').querySelector('[data-value="claude:unknown-cap"]').onclick();
assert.equal(modelButton.designModel.effort,'high','unconfirmed capabilities cleared the chosen effort');
assert.match(globalThis.document.getElementById('design-effort-note').textContent,/지원 미확인/);
const control=id=>globalThis.document.getElementById(id);
const pickDesign=async value=>{control('design-model').onclick();const option=designOptions().find(n=>n.dataset.value===value);assert.equal(option.textContent,value.slice(value.indexOf(':')+1),'option text must be the model id alone');option.onclick();await flush();assert.equal(control('design-model').textContent,value.slice(value.indexOf(':')+1));assert.equal(control('design-model').title,value.replace(':',' / '));};
const fastShown=shown=>{assert.equal(control('design-fast-state'),null);assert.equal(control('design-model').querySelector('[data-icon=down]'),null);const button=control('design-fast');assert.equal(button.hidden,!shown);const note=control(button.getAttribute('aria-describedby'));assert.equal(note.hidden,true,'Fast description must not occupy a visible line');if(shown){assert.equal(button.title,'Fast: 추가 사용량이 생길 수 있습니다.');assert.match(note.textContent,/Fast: 추가 사용량/);}};
const pressFast=async()=>{const button=control('design-fast'),before=button.getAttribute('aria-pressed');button.onclick();await flush();assert.equal(button.getAttribute('aria-pressed'),String(before!=='true'));assert.equal(modelPosts.at(-1).model.service_tier,before==='true'?'default':'priority');};
fastShown(false);assert.equal(control('design-effort-ticks').children.length,1);
await pickDesign('claude:opus');
assert.equal(modelPosts.at(-1).model.effort,'ultra');assert.match(control('design-effort-note').textContent,/ultra · 지원 목록에 없음/);
assert.equal(control('design-reasoning').disabled,false);assert.equal(control('design-reasoning').max,'4');
assert.deepEqual(control('design-effort-ticks').children.map(n=>n.getAttribute('label')),five);fastShown(false);
control('design-reasoning').value='4';control('design-reasoning').oninput();await flush();
assert.equal(modelPosts.at(-1).model.effort,'max');
const designTrack=(gaps,at)=>{assert.equal(control('design-reasoning').style['--gaps'],String(gaps));assert.equal(control('design-reasoning').style['--at'],String(at));};
control('design-reasoning').value='1';control('design-reasoning').oninput();await flush();designTrack(4,1);assert.equal(modelPosts.at(-1).model.effort,'medium');
await pickDesign('xai:grok');assert.equal(control('design-reasoning').max,'3');
control('design-reasoning').value='3';control('design-reasoning').oninput();await flush();designTrack(3,3);assert.equal(modelPosts.at(-1).model.effort,'xhigh');
await pickDesign('codex:saved');designTrack(1,0);assert.equal(control('design-reasoning').max,'0');assert.equal(control('design-reasoning').disabled,false);fastShown(true);await pressFast();await pressFast();
await pickDesign('claude:disabled');
assert.equal(modelPosts.at(-1).model.effort,'high','empty capability list cleared effort in /design/model');
assert.equal(control('design-reasoning').disabled,true);assert.equal(control('design-reasoning').max,'0');designTrack(1,0);assert.match(control('design-effort-note').textContent,/high · 강도 미지원/);fastShown(false);
console.log('PASS design slider variables: five/index 1, four/index 3, zero and one level; one level enabled, zero disabled');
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
fetchedRuns=[designLine(3,'gap after reconnect')];dn=designReads.length;n=requests.length;
document.hidden=true;F.dispatch('visibilitychange',{});const hiddenDesign=designRoot.innerHTML;
await frame('log',designFrame(fetchedRuns));await tables(['design_turns']);await flush();
assert.equal(designRoot.innerHTML,hiddenDesign);assert.equal(designReads.length,dn);assert.equal(requests.length,n);
document.hidden=false;F.dispatch('visibilitychange',{});await flush();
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
// Commentary uses the same run cursor, including fragments arriving in later pushes.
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
// Work log follow: only the bottom of an open box follows new rows.
const followTurn=(id,run)=>({id,text:'follow '+id,delivery:'running',run_id:run,created_at:'2026-10-17T00:00:00Z'});
const followRuns=(run,seqs)=>[{run,header:`run ${run} theora-designer/designer/a1/design-r1 [running]`,open:true,events:seqs.map(([seq,text])=>workEvent(seq,{kind:'tool_call',call:'c'+seq,label:'read_file',text}))}];
const followPush=async(run,seqs)=>{await frame('log',{project:'A',goal:'theora-designer',task:'designer',runs:followRuns(run,seqs),after:999});await flush();};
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
control('design-reasoning').value='0';control('design-reasoning').oninput();await flush();assert.equal(modelPosts.at(-1).model.effort,'low');
await pickDesign('codex:saved');fastShown(true);await pressFast();await pressFast();
await pickDesign('claude:unknown-cap');fastShown(false);assert.equal(control('design-effort-ticks').children.length,1);assert.match(control('design-effort-note').textContent,/high · 지원 미확인/);
await pickDesign('claude:disabled');assert.equal(modelPosts.at(-1).model.effort,'high');assert.match(control('design-effort-note').textContent,/강도 미지원/);
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
console.log('PASS Telegram chat capabilities: five Claude levels/Fast hidden, confirmed Codex Fast, unknown current only, outside saved effort preserved and slider enabled, empty-list /design/model retains effort');

// Decision cards ask one to four questions and answer them together.
globalThis.location.pathname='/design/7';
const cardData={questions:[
 {title:'어떻게 진행할까요?',description:'방법 설명',recommended:'a',options:[{id:'a',label:'첫째',description:'차례대로'},{id:'b',label:'둘째'}]},
 {title:'두 번째 질문',recommended:'b',options:[{id:'a',label:'가'},{id:'b',label:'나'}]}
]};
detail.chat.pending=false;detail.chat.pending_choice=73;
detail.turns=[
 {id:71,text:'첫 질문',answer:'질문입니다',delivery:'done',decision:cardData},
 {id:72,kind:'answer',source_turn_id:71,text:'어떻게 진행할까요?: <b>첫째</b>\n두 번째 질문: 직접\n  어떻게 진행할까요?: 가짜',answer:'이어갑니다',delivery:'done'},
 {id:73,text:'다음 질문',answer:'또 질문입니다',delivery:'done',decision:cardData},
 {id:74,text:'닫힌 질문',answer:'취소됨',delivery:'done',decision:cardData},
 {id:75,text:'옛 질문',answer:'옛 답',delivery:'done',decision:{questions:[{title:'옛 질문 제목',options:[{id:'a',label:'하나'}]}]}},
 {id:76,kind:'answer',source_turn_id:75,text:'# Choice answer · source 75\noption: a\n\n# Question\n{}',answer:'이어갑니다',delivery:'done'}
];
const drawChoices=async()=>{await api.draw(designRoot,7,'running',()=>globalThis.location.pathname==='/design/7');await flush();};
await drawChoices();
const answeredCard=designRoot.querySelector('[data-choice="71"]');
const answeredLines=answeredCard.querySelectorAll('[data-user]');
assert.equal(answeredLines.length,2);
assert.equal(answeredLines[0].textContent,'✓ 어떻게 진행할까요?: <b>첫째</b>');
assert.equal(answeredLines[1].textContent,'✓ 두 번째 질문: 직접\n  어떻게 진행할까요?: 가짜');
assert.equal(answeredCard.querySelector('b'),null,'answer was interpreted as HTML');
assert.equal(answeredCard.querySelectorAll('input,button').length,0);
const answerBubble=designRoot.querySelector('[data-message="72:user"]');
assert.equal(answerBubble.children[0].textContent,'결정 카드에 답함');
assert.equal(answerBubble.querySelector('.design-message').textContent,'어떻게 진행할까요?: <b>첫째</b>\n두 번째 질문: 직접\n  어떻게 진행할까요?: 가짜');
assert.equal(designRoot.querySelector('[data-choice="74"]').querySelectorAll('input,button').length,0);
const oldCard=designRoot.querySelector('[data-choice="75"]');
assert.equal(oldCard.querySelectorAll('[data-user]').length,1);
assert.match(oldCard.textContent,/✓ # Choice answer/);
const waitingCard=designRoot.querySelector('[data-choice="73"]');
const questionCard=i=>waitingCard.querySelector(`[data-choice-question="${i}"]`);
const radios=i=>questionCard(i).querySelectorAll('[data-choice-option]');
assert.equal(radios(0).length,3,'the first question shows its options and direct input');
assert.equal(questionCard(1).querySelector('[data-choice-fieldset]').hidden,true,'a later question shows only its title');
assert.ok(waitingCard.querySelectorAll('[data-choice-option]').length===3,'only one question is expanded');
assert.ok([...radios(0)].every(r=>!r.checked),'recommendation selected an answer');
assert.equal(control('design-send').hidden,true);
radios(0)[0].onchange();await flush();
assert.equal(questionCard(0).querySelector('[data-choice-fold]').hidden,false);
assert.equal(questionCard(0).querySelector('[data-choice-fold]').textContent,'✓ 어떻게 진행할까요?: 첫째');
assert.equal(questionCard(0).querySelector('[data-choice-fieldset]').hidden,true);
assert.equal(questionCard(1).querySelector('[data-choice-fieldset]').hidden,false,'the next unanswered question opened');
const text=control('design-text'),sendButton=control('design-send');
text.value='카드 전 작성값';text.fire('input');await flush();
assert.deepEqual(composeRecords.get(7),{text:'카드 전 작성값',files:[]},'the pre-card draft was not saved');
const cardWrites=composeWrites.length;
globalThis.document.activeElement=null;
radios(1)[2].onchange();await flush();
assert.equal(text.disabled,false);assert.equal(text.value,'');assert.equal(text.placeholder,'두 번째 질문에 답 입력');
assert.equal(globalThis.document.activeElement,text,'direct input did not focus the unlocked composer');
assert.equal(sendButton.hidden,false);assert.equal(sendButton.getAttribute('aria-label'),'이 답 적기');
assert.match(control('design-delivery-note').textContent,/^$/);
let finishChoice;choiceReply=new Promise(resolve=>finishChoice=resolve);
text.value='  직접 쓴 답\n';text.fire('input');text.oninput();await flush();
assert.equal(composeWrites.length,cardWrites,'typing a direct answer overwrote the stored draft');
assert.deepEqual(composeRecords.get(7),{text:'카드 전 작성값',files:[]},'typing a direct answer changed the stored draft');
await sendButton.onclick();await flush();
assert.equal(choicePosts.length,0,'folding direct input must not post');
assert.equal(questionCard(1).querySelector('[data-choice-fold]').textContent,'✓ 두 번째 질문:   직접 쓴 답\n');
assert.equal(text.value,'카드 전 작성값','the pre-card draft came back');
assert.equal(sendButton.getAttribute('aria-label'),'선택 보내기');
assert.match(control('design-delivery-note').textContent,/모두 답했습니다 · 선택 보내기/);
await sendButton.onclick();await flush();
assert.equal(sendButton.getAttribute('aria-label'),'답 확인 중…');
const posted=choicePosts.at(-1);
assert.deepEqual(posted.answers,[{option_id:'a'},{text:'  직접 쓴 답\n'}]);
assert.equal(posted.source_turn_id,73);assert.equal(posted.option_id,undefined);assert.equal(posted.text,undefined);
finishChoice({status:503,error:'다시 확인하세요'});await flush();
assert.equal(sendButton.getAttribute('aria-label'),'같은 답 재확인');
assert.match(control('design-delivery-note').textContent,/다시 확인하세요/);
choiceReply={status:409,error:'다른 곳에서 답했습니다'};
let reloads=0;
choiceReload=async()=>{
 if(++reloads>1)return;
 reloads=1;
 detail.chat.pending_choice=0;detail.turns.push({id:77,kind:'answer',source_turn_id:73,text:'다른 곳의 답',answer:'이어갑니다',delivery:'done'});
 await drawChoices();
};
await sendButton.onclick();await flush();
assert.deepEqual(choicePosts.at(-1),choicePosts.at(-2),'retry changed the original request');
const convergedCard=designRoot.querySelector('[data-choice="73"]');
assert.equal(convergedCard.querySelectorAll('input,button').length,0);
assert.equal(convergedCard.querySelector('[data-user]').textContent,'✓ 다른 곳의 답');
// Answering the last unanswered question by radio folds it too: the answered
// card and the direct-input path agree, so no fieldset stays open.
detail.turns.push({id:78,text:'라디오 질문',answer:'또 질문입니다',delivery:'done',decision:cardData});
detail.chat.pending_choice=78;choiceReload=()=>{};await drawChoices();
const radioCard=designRoot.querySelector('[data-choice="78"]'),radioQuestion=i=>radioCard.querySelector(`[data-choice-question="${i}"]`);
for(const [i,index] of [[0,1],[1,1]]) {radioQuestion(i).querySelectorAll('[data-choice-option]')[index].onchange();await flush();}
for(const i of [0,1]) {
 assert.equal(radioQuestion(i).querySelector('[data-choice-fieldset]').hidden,true,`question ${i} stayed expanded after the radio answer`);
 assert.equal(radioQuestion(i).querySelector('[data-choice-fold]').hidden,false,`question ${i} did not fold to its answer line`);
}
assert.equal(control('design-send').getAttribute('aria-label'),'선택 보내기','a fully radio-answered card must offer one send');
const cardSend=radioCard.querySelector('[data-choice-send]');
assert.equal(cardSend.disabled,false,'the folded card must offer its own 선택 보내기');
assert.equal(cardSend.textContent,'선택 보내기');
const radioPosts=choicePosts.length;cardSend.onclick();await flush();
assert.equal(choicePosts.length,radioPosts+1,'the card button did not post the answers');
assert.deepEqual(choicePosts.at(-1).answers,[{option_id:'b'},{option_id:'b'}]);
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
console.log('PASS design choices: multi-question cards with one expanded question, folded answered lines, composer direct input with stashed draft, one answers post, busy/retry/409 convergence, old-format answer as one line');

// Composer states use the real controller: sending never doubles as stopping.
// The card block above left the person's pre-card draft in storage; the composer
// checks below start from an empty draft of their own.
composeRecords.clear();
globalThis.location.pathname='/design/7';
detail.chat.pending_choice=0;detail.chat.pending=true;
detail.turns=[
 {id:80,text:'긴 사용자 글 '.repeat(100),answer:'첫 답',delivery:'done',created_at:'2026-10-17T00:00:00Z'},
 {id:81,text:'다음 글',answer:'둘째 답',delivery:'done'},
 {id:82,text:'대기 글',delivery:'queued'},
 {id:83,text:'취소한 글',delivery:'cancelled'},
 {id:84,text:'진행 글',delivery:'running'}
];
choiceReload=drawChoices;await drawChoices();
const elements=node=>node.children.filter(n=>n.tagName!=='#text');
const inputPanel=designRoot.querySelector('.design-input'),status=control('design-delivery-note').parentElement;
assert.deepEqual(elements(inputPanel).map(n=>n.id||n.className),['design-delivery-tools','design-files','design-compose','design-tools','design-model-note','design-error']);
assert.deepEqual(elements(status).map(n=>n.id),['design-delivery-note','design-edit-cancel','design-stop']);
assert.deepEqual(elements(designRoot.querySelector('.design-compose')).map(n=>n.id),['design-attach','design-text','design-send']);
assert.ok(control('design-attach').querySelector('svg[data-icon="plus"]'));
assert.doesNotMatch(control('design-attach').textContent,/\+/);
assert.equal(control('design-attach').getAttribute('aria-label'),'파일 첨부');
assert.equal(control('design-text').getAttribute('rows'),'1');
assert.deepEqual(elements(control('design-tools')).map(n=>n.id||n.className),['design-file-input','design-timing','design-model-tools','design-model-menu']);
assert.deepEqual(elements(designRoot.querySelector('.design-model-tools')).map(n=>n.id||n.className),['design-fast','design-model','design-effort','design-reasoning effort-control']);
assert.equal(elements(designRoot.querySelector('.design-reasoning'))[0].textContent,'추론');
const userRow=designRoot.querySelector('[data-message="80:user"]'),queue=userRow.querySelector('.design-queue');
assert.equal(userRow.querySelector('.design-user-row').querySelector('time'),null);
assert.equal(queue.children[0].tagName,'time');assert.match(queue.children[0].textContent,/^\d\d:\d\d$/);
assert.ok(userRow.children.indexOf(queue)>userRow.children.indexOf(userRow.querySelector('.design-user-row')));
for(const id of [80,81]){const answer=designRoot.querySelector(`[data-message="${id}:answer"]`);assert.equal(elements(answer)[0].textContent,'비서');assert.equal(answer.querySelectorAll('.assistant-answer-heading').length,1);}
for(const id of [82,83,84])assert.equal(designRoot.querySelector(`[data-message="${id}:answer"]`).querySelector('.assistant-answer-heading'),null);
assert.equal(status.hidden,false);assert.equal(control('design-delivery-note').textContent,'응답 중');
assert.equal(status.querySelector('time'),null);assert.equal(control('design-edit-cancel').hidden,true);
assert.equal(control('design-send').hidden,true);assert.equal(control('design-stop').hidden,false);assert.equal(control('design-stop').textContent,'중지');
assert.equal(designRoot.querySelectorAll('#design-stop').length,1);assert.equal(control('design-timing').hidden,false);
control('design-send').onclick();await flush();assert.deepEqual(composerPosts,[],'even a direct empty Send invocation must not stop');
control('design-steer-mode').onclick();assert.equal(control('design-steer-mode').getAttribute('aria-pressed'),'true');assert.match(control('design-delivery-note').textContent,/현재 단계가 끝나면 반영/);
control('design-queue-mode').onclick();assert.equal(control('design-queue-mode').getAttribute('aria-pressed'),'true');
const input=control('design-text');
await designRoot.querySelector('[data-queue="82"]').querySelector('[data-queue-action="edit"]').onclick();
assert.match(control('design-delivery-note').textContent,/대기 메시지 수정 중/);assert.equal(control('design-edit-cancel').hidden,false);
control('design-edit-cancel').onclick();assert.equal(input.value,'대기 글');assert.equal(control('design-edit-cancel').hidden,true);
input.value='   ';input.oninput();assert.equal(control('design-send').hidden,true);
const file=new Blob(['첨부'],{type:'text/plain'});file.name='note.txt';
control('design-file-input').onchange({target:{files:[file],value:''}});await flush();
assert.match(control('design-files').textContent,/note.txt/);assert.equal(control('design-send').hidden,false,'attachment-only send');
control('design-files').querySelector('[data-remove-file]').onclick();assert.equal(control('design-send').hidden,true);
input.value='추가 지시';input.oninput();assert.equal(control('design-send').hidden,false);assert.equal(control('design-send').getAttribute('aria-label'),'보내기 (Ctrl+Enter)');
await control('design-send').onclick();await flush();assert.equal(composerPosts.at(-1).path,'/design/send');assert.equal(composerPosts.at(-1).body.mode,'queue');
input.value='';input.oninput();assert.equal(control('design-send').hidden,false,'uncertain send remains available without draft');
await control('design-send').onclick();await flush();assert.deepEqual(composerPosts.at(-1),composerPosts.at(-2),'retry must keep its send intent');
let finishStop;composerReply=new Promise(resolve=>finishStop=resolve);
const stopping=control('design-stop').onclick();await flush();
assert.deepEqual(composerPosts.at(-1),{path:'/design/stop',body:{chat:7,turn:84}});
assert.equal(control('design-stop').disabled,true);assert.equal(control('design-stop').textContent,'생성 정리 중');
assert.equal(control('design-send').getAttribute('aria-label'),'보내기 (Ctrl+Enter)');assert.equal(control('design-send').disabled,true);
const stopCount=composerPosts.length;await control('design-send').onclick();assert.equal(composerPosts.length,stopCount,'Send while stopping must not issue another stop');
detail.turns.at(-1).error='사용자 정지';detail.chat.pending=false;detail.chat.stopping=true;
finishStop({status:200});await stopping;await flush();
assert.equal(control('design-stop').disabled,true);assert.equal(control('design-stop').textContent,'생성 정리 중');assert.equal(control('design-timing').hidden,true);
// Start a fresh idle editor to clear the deliberate uncertain-send fixture.
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
globalThis.location.pathname='/design/7';detail.chat.stopping=false;await drawChoices();
assert.equal(control('design-send').hidden,true);assert.equal(control('design-stop').hidden,true);assert.equal(control('design-timing').hidden,true);assert.equal(control('design-delivery-note').parentElement.hidden,true);
detail.chat.queue_paused=true;await drawChoices();assert.match(control('design-delivery-note').textContent,/대기열 자동 전송 정지/);assert.equal(control('design-delivery-note').parentElement.hidden,false);
detail.chat.queue_paused=false;detail.chat.pending_choice=81;await drawChoices();assert.match(control('design-delivery-note').textContent,/결정 카드에 먼저 답하세요/);
globalThis.location.pathname='/tasks';designRoot.replaceChildren();for(const observer of MutationObserver.all)observer.check();
console.log('PASS composer: plus SVG without text +, attachment label, one-row textarea; status/files/box/settings order, model-only chip and Fast description, bubble time, one shared profile per answer; empty/whitespace/attachment/retry Send, sole Stop POST and disabled cleanup, running-only modes, idle/paused/choice status');
