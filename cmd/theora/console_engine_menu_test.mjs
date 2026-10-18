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
 menuData.execution={contract:1,generation:0};menuData.engine.ui_pid=100;state.uiRevision=undefined;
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
const refresh=()=>run('refreshOnce()');
const show=()=>{$('engine').onclick();assert.equal($('engine-menu').matches(':popover-open'),true);assert.equal($('engine').getAttribute('aria-expanded'),'true');};
const labels=()=>$('engine-menu').querySelectorAll('[role="menuitem"]').map(n=>n.textContent);
await refresh();assert.equal($('run-mode'),null);
data.execution.contract=0;await refresh();assert.match($('run-mode').textContent,/Alpha/);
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
const settings={accounts:[],models:{},roles:Object.fromEntries(['implementer','reviewer','maestro','designer','briefer','curator','retro'].map(k=>[k,[]])),telegram:{}};
const root=document.createElement('div');
for(const tab of ['accounts','roles','budget','notify']){
 root.innerHTML=V.settings(settings,tab);assert.equal(root.querySelector('.settings-exit'),null);assert.doesNotMatch(root.textContent,/엔진 끄기|UI 종료/);
}
// HTTP acknowledgement is not engine arrival: retain the exact original button.
data.engine.state='stopped';await refresh();show();
const original=$('engine-menu').querySelector('[data-action="engine-start"]');
run('menuFinish=false');original.click();await flush();
assert.ok(run('state.enginePending'));assert.equal(original.disabled,true,'original button released before engine arrival');
data.engine.state='running';await refresh();
assert.equal(run('state.enginePending'),null);assert.equal(original.disabled,false,'original button not released on engine arrival');run('menuFinish=true');
// Same UI revision, new process: this also completes the SSE restart notice.
run('events.handlers.ui()');const revision=data.engine.ui_revision;data.engine.ui_pid++;
await refresh();await refresh();assert.equal(data.engine.ui_revision,revision);assert.equal(run('menuReloads'),1);
console.log('PASS engine menu: header DOM, contract 0/1 chip, always-visible states, popover/ARIA/coordinates, single POST per item, pending labels, all settings tabs, same-revision ui_pid reload once');
