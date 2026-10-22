// Shipped console actions and source-scoped SSE observations with an isolated HTTP boundary.
import assert from 'node:assert/strict';
import {document,run,flush,move,V,projects,engines,snapshot,executionControls} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id);
await move('/tasks?project=A&view=status');
run(`
 const menuData=JSON.parse(JSON.stringify(state.snapshot)), menuFetch=fetch;
 const menuPosts=[];let menuRelease=null,menuHold=false,menuReloads=0,menuFinish=true;
 menuData.execution={contract:1,generation:0};
 fetch=async(path,options)=>{
  if(options?.method==='POST'){
   const url=new URL(path,location);menuPosts.push([url.pathname,url.searchParams.get('project')]);
   if(menuHold)await new Promise(resolve=>menuRelease=resolve);
   if(menuFinish && ['/engine/start','/engine/stop'].includes(url.pathname)){
    const source=url.searchParams.get('project'),old=sourceViews.get(source).engine;
    const engine={...old,state:url.pathname==='/engine/start'?'running':'stopped',restarting:false};
    if(source===currentProject())menuData.engine=engine;
    screenRows({project:source,engine});
   }
   return {ok:true,status:200,text:async()=>'{}'};
  }
  return menuFetch(path,options);
 };
 location.reload=()=>menuReloads++;
`);
const data=run('menuData');
const refresh=()=>run('screenRows({project:currentProject(),engine:menuData.engine,execution:menuData.execution});refreshOnce()');
const show=()=>{$('engine').onclick();assert.ok($('engine-menu').matches(':popover-open'));};
const item=(action,source='A')=>$('engine-menu').querySelector('[data-action="'+action+'"][data-source="'+source+'"]');
const labels=()=>$('engine-menu').querySelectorAll('[role="menuitem"]').map(n=>n.textContent);
for(const [contract,state] of [[0,'stopped'],[0,'running'],[1,'stopped']]){
 data.execution.contract=contract;data.engine.state=state;await refresh();show();
 assert.ok(item('engine-start'));assert.equal(item('engine-stop'),null);assert.equal(item('engine-reload'),null);
 assert.equal(document.querySelector('#goal-board [data-action="goal-start"]'),null);
 $('engine-menu').hidePopover();
 if(contract===0 && state==='running'){
  assert.ok($('engine').textContent.includes('엔진 실행 중'));
  snapshot.engine=data.engine;executionControls.A=data.execution;
  await move('/projects');
  const cell=document.querySelector('.project-table [data-action="engine-start"][data-source="A"]')?.closest('td');
  assert.ok(cell);assert.ok(cell.textContent.includes('엔진 실행 중'));
  assert.equal(cell.querySelector('[data-action="engine-stop"]'),null);
  await move('/tasks?project=A&view=status');
 }
}
for(const [state,restarting,label] of [['running',false,'엔진 실행 중'],['running',true,'엔진 재시작 중'],['stopped',false,'엔진 꺼짐']]){
 data.engine.state=state;data.engine.restarting=restarting;await refresh();
 assert.ok($('engine').textContent.includes(label));show();
 assert.ok(item(state==='stopped'?'engine-start':'engine-stop'));
 assert.equal(!!item('engine-reload'),state!=='stopped');$('engine-menu').hidePopover();
}
data.engine.restarting=false;await refresh();
$('engine').bounds={bottom:74,right:400};document.documentElement.clientWidth=500;
show();
assert.match($('engine-menu').querySelector('[data-action="engine-start"]').getAttribute('title'),/Task.*자동시작.*초기화/);
$('engine-menu').hidePopover();
for(const [action,path,waiting] of [['engine-start','/engine/start','켜는 중…'],['engine-reload','/engine/reload',null],['engine-stop','/engine/stop','끄는 중…'],['ui-restart','/ui/restart',null]]){
 show();const button=action==='ui-restart'?$('engine-menu').querySelector('[data-action="ui-restart"]'):item(action);assert.ok(button);
 run('menuHold=true');button.click();await flush();
 assert.equal($('engine-menu').matches(':popover-open'),false);
 assert.deepEqual(Array.from(run('menuPosts.at(-1)')),[path,action==='ui-restart'?null:'A']);assert.equal(button.disabled,true);
 if(waiting){show();assert.ok(labels().includes(waiting));$('engine-menu').hidePopover();}
 run('menuRelease();menuHold=false');await flush();assert.equal(button.disabled,false);
 if(waiting)assert.equal(run('state.enginePending'),null);
}
// An accepted start remains pending until that source, not another engine, arrives.
data.engine.state='stopped';await refresh();show();const original=item('engine-start');run('menuFinish=false');original.click();await flush();
assert.ok(run('state.enginePending'));assert.equal(original.disabled,true);
run('screenRows({project:"B",engine:{...sourceViews.get("B").engine,state:"running"}})');await flush();assert.ok(run('state.enginePending'));
data.engine.state='running';await refresh();assert.equal(run('state.enginePending'),null);assert.equal(original.disabled,false);run('menuFinish=true');
console.log('PASS engine menu: contract 0/1 cold start, observed states, source-scoped POSTs, pending until matching engine arrives, UI restart is shared');
// Filtered-out engines still deliver named, independent event notices through SSE.
const emit=(project,engine)=>run('('+JSON.stringify(project)+'===currentProject()?events:projectStreams.get('+JSON.stringify(project)+')).handlers.rows({data:'+JSON.stringify(JSON.stringify({project,engine}))+'})');
const engineA={...data.engine,rebuild:{stage:'building',head:'alpha-head'}};
const engineB={...run('sourceViews.get("B").engine'),rebuild:{stage:'failed',head:'beta-head',error:'compile failed'}};
await emit('A',engineA);await emit('B',engineB);await flush();
const notice=source=>$('toasts').querySelector('[data-toast-key="rebuild:'+source+'"]');
assert.ok(notice('A').textContent.includes('Alpha'));assert.ok(notice('B').textContent.includes('Beta'));assert.ok(notice('B').textContent.includes('compile failed'));
const betaNotice=notice('B');await emit('B',engineB);assert.equal(notice('B'),betaNotice);
await emit('A',{...engineA,rebuild:null});assert.equal(notice('A'),null);assert.equal(notice('B'),betaNotice);
console.log('PASS project engine events: filtered-out Beta SSE error is named, independent of Alpha rebuild and deduplicated');
const lifecycle=source=>$('toasts').querySelector('[data-toast-key="engine-state:'+source+'"]');
for(const intermediate of [true,false]){
 const baseline={...run('sourceViews.get("B")'),engine:{...engineB,rebuild:null,state:'running',restarting:false,pid:101,last_exit:0}};
 await run('projectStreams.get("B").handlers.base({data:'+JSON.stringify(JSON.stringify({sources:[{project:'B',current:false,snapshot:baseline}]}))+'})');
 run('closeToast("engine-state:B")');
 const alpha=lifecycle('A');
 if(intermediate){
  await emit('B',{...baseline.engine,restarting:true,pid:301,last_exit:3});
  assert.notEqual(lifecycle('B')?.getAttribute('role'),'alert');
  assert.equal($('toasts').querySelector('[data-toast-key="engine-restart:B"]').getAttribute('role'),'status');
 }
 const next={...baseline.engine,pid:102,last_exit:3};
 await emit('B',next);await flush();
 const complete=lifecycle('B');assert.ok(complete);assert.equal(complete.getAttribute('role'),'status');assert.equal(complete.dataset.message,'Beta · 엔진 교체 완료');
 assert.equal($('toasts').querySelector('[data-toast-key="engine-restart:B"]'),null);
 await emit('B',next);assert.equal(lifecycle('B'),complete);assert.equal(lifecycle('A'),alpha);
}
const failed={...run('sourceViews.get("B").engine'),restarting:true,pid:301,last_exit:1}, alpha=lifecycle('A');
await emit('B',failed);
const failure=lifecycle('B');assert.equal(failure.getAttribute('role'),'alert');assert.equal(failure.dataset.message,'Beta · 엔진 오류 · exit 1');
await emit('B',failed);assert.equal(lifecycle('B'),failure);assert.equal(lifecycle('A'),alpha);
console.log('PASS SSE engine exits: 0→3 replacement with or without intermediate restart is status, exit 1 is a source-scoped deduplicated alert');
await move('/tasks?project=B&view=status');
const liveB={...run('sourceViews.get("B").engine'),state:'running'};
await emit('B',liveB);await flush();
const readError={error:'bad runtime',ui_page:liveB.ui_page,ui_style:liveB.ui_style,ui_revision:liveB.ui_revision};
const priorState=$('toasts').querySelector('[data-toast-key="engine-state:B"]');
await emit('B',readError);await flush();
assert.ok($('engine').textContent.includes('상태 확인 불가'));assert.equal($('engine').title,'bad runtime');show();
for(const action of ['engine-start','engine-stop','engine-reload'])assert.equal(item(action,'B'),null);
assert.ok($('engine-menu').textContent.includes('상태 확인 불가'));$('engine-menu').hidePopover();
assert.ok(document.querySelector('tr[data-task="B/g/t"]'));
const readNotice=$('toasts').querySelector('[data-toast-key="engine-read:B"]');assert.ok(readNotice.textContent.includes('Beta'));assert.ok(readNotice.textContent.includes('bad runtime'));
assert.equal($('toasts').querySelector('[data-toast-key="engine-state:B"]'),priorState);
await emit('B',readError);assert.equal($('toasts').querySelector('[data-toast-key="engine-read:B"]'),readNotice);
await emit('B',liveB);await flush();assert.equal($('toasts').querySelector('[data-toast-key="engine-read:B"]'),null);
show();assert.ok(item('engine-stop','B'));assert.ok(item('engine-reload','B'));$('engine-menu').hidePopover();
await move('/tasks?project=A&view=status');
console.log('PASS engine observation failure retains its diagnostic and offers no guessed engine action');


const settings={accounts:[],models:{},roles:Object.fromEntries(['implementer','reviewer','maestro','briefer','curator','retro'].map(k=>[k,[]])),telegram:{}};
const root=document.createElement('div');
for(const tab of ['accounts','roles','execution','notify']){
 root.innerHTML=V.settings(settings,tab);assert.equal(root.querySelector('.settings-exit'),null);assert.doesNotMatch(root.textContent,/엔진 끄기|UI 종료/);
 assert.deepEqual(root.querySelectorAll('.settings-nav a').map(n=>[n.getAttribute('href'),n.textContent]),[['/settings/accounts','Provider 계정'],['/settings/roles','Role·모델'],['/settings/execution','실행 설정'],['/settings/mcp','MCP'],['/settings/chat','대화'],['/settings/notify','알림'],['/settings/theme','테마']]);
 assert.equal(root.querySelector('.settings-nav .active').getAttribute('href'),'/settings/'+tab);
}
settings.roles_inherited={maestro:'implementer',briefer:'maestro'};
root.innerHTML=V.settings(settings,'roles');
assert.equal(root.querySelectorAll('[data-role]').length,6);assert.equal(root.querySelector('[data-role="babysitter"]'),null);
for(const [name,parent] of Object.entries(settings.roles_inherited))assert.equal(root.querySelector(`[data-role="${name}"] .role-inherited`).textContent,V.roleName(parent)+' 설정을 따름');
assert.deepEqual(root.querySelectorAll('[data-table="roles"] tbody[data-role]').map(n=>n.dataset.role).slice(0,4),['implementer','reviewer','maestro','briefer']);
for(const name of ['curator','retro']){const card=root.querySelector(`[data-role="${name}"]`);assert.equal(card.dataset.off,'true');assert.ok(card.querySelectorAll('[data-pick]').some(n=>n.dataset.pick===''&&n.textContent==='끄기'));}
assert.equal(root.querySelector('[data-role="designer"]'),null);
settings.roles.implementer=Array.from({length:8},()=>({provider:'codex',model:'sol',effort:'high'}));root.innerHTML=V.settings(settings,'roles');
assert.deepEqual(root.querySelectorAll('[data-table="roles"] tbody[data-role]').map(n=>n.dataset.role),V.roleTableOrder);assert.equal(root.querySelector('[data-role="implementer"]').querySelectorAll('tr[data-role-row]').length,8);
const attack=`<img onerror="bad()"> ' javascript:bad()`, decode=s=>s.replace(/&(?:lt|gt|quot|#39|amp);/g,x=>({'&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'",'&amp;':'&'}[x]));
const render=html=>{root.innerHTML=html;const walk=n=>{n._text=decode(n._text);for(const c of n.children)walk(c);};walk(root);assert.equal(root.querySelectorAll('img,script,[onerror],[onclick]').length,0);};
settings.roles_inherited.briefer=attack;render(V.settings(settings,'roles'));assert.equal(root.querySelector('[data-role="briefer"] .role-inherited').textContent,attack+' 설정을 따름');
render(V.budgetCard({error:attack}));assert.ok(root.querySelector('.error-text').textContent.includes(attack));
render(V.budgetCard(null));assert.match(root.textContent,/예산 정보를 읽지 못했습니다/);
const keys=['core_lines','core_package_lines','cmd_theora_lines','core_packages','sqlite_tables'];
render(V.budgetCard({root:attack,limits:Object.fromEntries(keys.map(k=>[k,10])),measured:Object.fromEntries(keys.map((k,i)=>[k,i?9:8]))}));
assert.ok(root.querySelector('.mono').textContent.includes(attack));const budgetRows=root.querySelectorAll('tbody tr');assert.equal(budgetRows.length,5);
assert.deepEqual(budgetRows.map(n=>n.children[0].textContent),['core 합계 줄','최대 core 패키지 줄','cmd/theora 줄','core 패키지 수','SQLite 테이블 수']);
assert.deepEqual(budgetRows.map(n=>n.classList.contains('warning')),[false,true,true,true,true]);assert.match(budgetRows[0].textContent,/80.0%/);
render(V.budgetCard({root:attack,limits:Object.fromEntries(keys.map(k=>[k,attack])),measured:Object.fromEntries(keys.map(k=>[k,attack]))}));
for(const row of root.querySelectorAll('tbody tr'))for(const cell of row.children.slice(1,3))assert.equal(cell.textContent,attack);
console.log('PASS settings views: six roles, optional off/shorter column, inherited labels/live-settings explanation; budget errors/escape/root/all keys/90% warning');

const savedRevision=data.engine.revision,savedUIRevision=data.engine.ui_revision;data.engine.revision=attack;data.engine.ui_revision=attack;await refresh();
assert.ok($('engine').title.includes('revision '+attack+' · UI '+attack));assert.equal($('engine').querySelectorAll('img,script,[onerror],[onclick]').length,0);
data.engine.revision=savedRevision;data.engine.ui_revision=savedUIRevision;await refresh();
run('events.handlers.ui()');await run('screenBase({sources:[{project:currentProject(),snapshot:JSON.parse(JSON.stringify(menuData))}]})');await refresh();
assert.equal(run('menuReloads'),0);assert.equal($('toasts').querySelector('[data-toast-key="ui"]'),null);
settings.retro={role_set:false,every:'off',at:'09:00'};
root.innerHTML=V.settings(settings,'notify');assert.match(root.textContent,/역할 미설정/);assert.match(root.textContent,/지금 한 번 실행/);
console.log('PASS notify retro role/run labels');
