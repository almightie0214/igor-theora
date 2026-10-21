// Shipped console controller and views; API and native popover boundary isolated.
import assert from 'node:assert/strict';
import {document,run,flush,move,V} from './console_project_route_test.mjs';
const $=id=>document.getElementById(id);
await move('/tasks?view=status');
assert.equal(document.querySelector('header a[href="/status"]'),null);
assert.equal($('engine').tag,'button');
assert.equal($('engine').getAttribute('aria-haspopup'),'menu');
assert.equal($('engine-menu').hasAttribute('popover'),true);
assert.equal(document.querySelector('header').contains($('engine-menu')),false);
run(`
 const menuData=JSON.parse(JSON.stringify(state.snapshot)), menuFetch=fetch;
 const menuPosts=[];let menuRelease=null,menuHold=false,menuReloads=0,menuFinish=true;
 menuData.execution={contract:1,generation:0};
 fetch=async(path,options)=>{
  if(options?.method==='POST'){
   path=new URL(path,location).pathname;menuPosts.push(path);
   if(menuHold)await new Promise(resolve=>menuRelease=resolve);
   if(menuFinish&&path==='/engine/start')menuData.engine.state='running';
   if(menuFinish&&path==='/engine/stop')menuData.engine.state='stopped';
   return {ok:true,status:200,text:async()=>'{}'};
  }
  if(path==='/api/snapshot')return {ok:true,json:async()=>JSON.parse(JSON.stringify(menuData))};
  return menuFetch(path,options);
 };
 location.reload=()=>menuReloads++;
`);
const data=run('menuData');
const refresh=()=>run('screenRows({project:currentProject(),engine:menuData.engine,execution:menuData.execution});refreshOnce()');
const show=()=>{$('engine').onclick();assert.equal($('engine-menu').matches(':popover-open'),true);assert.equal($('engine').getAttribute('aria-expanded'),'true');};
const labels=()=>$('engine-menu').querySelectorAll('[role="menuitem"]').map(n=>n.textContent);
await refresh();assert.equal($('run-mode'),null);
data.execution.contract=0;await refresh();assert.match($('run-mode').textContent,/Alpha/);
assert.match($('engine-actions').querySelector('[data-action="run-start"]').getAttribute('title'),/Ctrl\+C/);
show();assert.match($('engine-menu').querySelector('[data-action="engine-start"]').getAttribute('title'),/Ctrl\+C/);$('engine-menu').hidePopover();
data.execution.contract=1;await refresh();assert.equal($('run-mode'),null);
for(const [state,restarting,label,items] of [
 ['running',false,'엔진 실행 중',['다시 확인','UI 재시작','엔진 끄기']],
 ['running',true,'엔진 재시작 중',['다시 확인','UI 재시작','엔진 끄기']],
 ['stopped',false,'엔진 꺼짐',['엔진 켜기','UI 재시작']]
]){
 data.engine.state=state;data.engine.restarting=restarting;await refresh();
 assert.equal($('engine').hidden,false);assert.equal($('engine').textContent,label);
 assert.match($('engine').title,/revision.*UI.*restarts.*last exit.*pid/);
 show();assert.deepEqual(labels(),items);
 $('engine-menu').hidePopover();assert.equal($('engine').getAttribute('aria-expanded'),'false');
}
$('engine').bounds={bottom:74,right:400};document.documentElement.clientWidth=500;
show();assert.equal($('engine-menu').style.top,'78px');assert.equal($('engine-menu').style.right,'100px');
assert.match($('engine-menu').querySelector('[data-action="engine-start"]').getAttribute('title'),/Task.*자동시작.*초기화/);
$('engine-menu').hidePopover();
for(const [action,path,waiting] of [['engine-start','/engine/start','켜는 중…'],['engine-reload','/engine/reload',null],['engine-stop','/engine/stop','끄는 중…'],['ui-restart','/ui/restart',null]]){
 show();const button=$('engine-menu').querySelector(`[data-action="${action}"]`);assert.ok(button);
 run('menuHold=true');button.click();await flush();
 assert.equal($('engine-menu').matches(':popover-open'),false);assert.equal($('engine').getAttribute('aria-expanded'),'false');
 assert.equal(run('menuPosts').filter(p=>p===path).length,1);
 assert.equal(button.disabled,true,'original engine button must remain disabled while POST is pending');
 if(waiting)assert.equal($('engine').textContent,waiting);
 run('menuRelease();menuHold=false');await flush();
 assert.equal(button.disabled,false,'original engine button must be released on completion');
 if(action==='engine-reload')assert.match($('toasts').textContent,/엔진이 설정·main·인증을 다시 확인합니다/);
 if(waiting){assert.equal(run('state.enginePending'),null);assert.equal($('engine').textContent,action==='engine-start'?'엔진 실행 중':'엔진 꺼짐');}
}
const settings={accounts:[],models:{},roles:Object.fromEntries(['implementer','reviewer','maestro','briefer','curator','retro'].map(k=>[k,[]])),telegram:{}};
const root=document.createElement('div');
for(const tab of ['accounts','roles','execution','notify']){
 root.innerHTML=V.settings(settings,tab);assert.equal(root.querySelector('.settings-exit'),null);assert.doesNotMatch(root.textContent,/엔진 끄기|UI 종료/);
 assert.deepEqual(root.querySelectorAll('.settings-nav a').map(n=>[n.getAttribute('href'),n.textContent]),[['/settings/accounts','Provider 계정'],['/settings/roles','Role·모델'],['/settings/execution','실행 설정'],['/settings/mcp','MCP'],['/settings/chat','대화'],['/settings/notify','알림'],['/settings/theme','테마']]);
 assert.equal(root.querySelector('.settings-nav .active').getAttribute('href'),'/settings/'+tab);assert.equal(root.querySelector('.settings-heading .mono').textContent,'.theora/config/theora.json');
}
// Render all six roles, inherited labels and the optional-off choices.
settings.roles_inherited={maestro:'implementer',briefer:'maestro'};
root.innerHTML=V.settings(settings,'roles');
assert.equal(root.querySelectorAll('[data-role]').length,6);assert.equal(root.querySelector('[data-role="babysitter"]'),null);
assert.match(root.querySelector('.settings-heading').textContent,/다음 run부터 씁니다/);
for(const [name,parent] of Object.entries(settings.roles_inherited))assert.equal(root.querySelector(`[data-role="${name}"] .role-inherited`).textContent,V.roleName(parent)+' 설정을 따름');
assert.deepEqual(root.querySelectorAll('.role-col')[0].querySelectorAll('.role').slice(0,2).map(n=>n.dataset.role),['implementer','maestro']);
assert.deepEqual(root.querySelectorAll('.role-col')[1].querySelectorAll('.role').slice(0,2).map(n=>n.dataset.role),['reviewer','briefer']);
for(const name of ['curator','retro']){const card=root.querySelector(`[data-role="${name}"]`);assert.equal(card.dataset.off,'true');assert.ok(card.querySelectorAll('[data-pick]').some(n=>n.dataset.pick===''&&n.textContent==='끄기'));}
assert.equal(root.querySelector('[data-role="designer"]'),null);
// Enlarging the left column moves the first optional card to the shorter right one.
settings.roles.implementer=Array.from({length:8},()=>({provider:'codex',model:'sol',effort:'high'}));root.innerHTML=V.settings(settings,'roles');
assert.equal(root.querySelector('[data-role="curator"]').parent,root.querySelectorAll('.role-col')[1]);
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
// Both revision fields are escaped in the actual header attribute sink.
const savedRevision=data.engine.revision,savedUIRevision=data.engine.ui_revision;data.engine.revision=attack;data.engine.ui_revision=attack;data.execution.contract=0;data.engine.state='stopped';await refresh();
const runTitle=$('engine-actions').querySelector('[data-action="run-start"]');assert.ok(decode(runTitle.getAttribute('title')).includes('revision '+attack+' · UI '+attack));assert.equal($('engine-actions').querySelectorAll('img,script,[onerror],[onclick]').length,0);
data.engine.revision=savedRevision;data.engine.ui_revision=savedUIRevision;data.execution.contract=1;await refresh();
// HTTP acknowledgement is not engine arrival: retain the exact original button.
data.engine.state='stopped';await refresh();show();
const original=$('engine-menu').querySelector('[data-action="engine-start"]');
run('menuFinish=false');original.click();await flush();
assert.ok(run('state.enginePending'));assert.equal(original.disabled,true,'original button released before engine arrival');
data.engine.state='running';await refresh();
assert.equal(run('state.enginePending'),null);assert.equal(original.disabled,false,'original button not released on engine arrival');run('menuFinish=true');
// Same files after a UI restart: a reconnect base closes the notice in place.
run('events.handlers.ui()');
await run('screenBase({sources:[{project:currentProject(),snapshot:JSON.parse(JSON.stringify(menuData))}]})');await refresh();
assert.equal(run('menuReloads'),0);assert.equal($('toasts').querySelector('[data-toast-key="ui"]'),null);
console.log('PASS engine menu: header DOM, contract 0/1 chip, states, popover/ARIA/coordinates, single POST per item, pending labels, settings tabs, same-file restart closes notice without reload');

settings.retro={role_set:false,every:'off',at:'09:00'};
root.innerHTML=V.settings(settings,'notify');assert.match(root.textContent,/역할 미설정/);assert.match(root.textContent,/지금 한 번 실행/);
settings.budget={limits:{core_lines:10000},measured:{core_lines:9000},next_step:{core_lines:15000}};
root.innerHTML=V.settings(settings,'execution');assert.match(root.querySelector('.budget-card tbody tr').textContent,/다음 단계 15000/);
console.log('PASS notify retro role/run labels and budget next step row');
