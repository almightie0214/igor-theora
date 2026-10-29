// Shipped console's single engine actions with an isolated HTTP boundary.
import assert from 'node:assert/strict';
import {document,run,flush,move,V,projects,snapshot} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id);
await move('/tasks?project=A&view=status');
run(`
 const menuData=JSON.parse(JSON.stringify(state.snapshot)), menuFetch=fetch;
 const menuPosts=[];let menuRelease=null,menuHold=false,menuReloads=0,menuFinish=true;
 menuData.execution={available:true,generation:0};
 fetch=async(path,options)=>{
  if(options?.method==='POST'){
   const url=new URL(path,location);menuPosts.push([url.pathname,url.searchParams.get('project')]);
   if(menuHold)await new Promise(resolve=>menuRelease=resolve);
   if(menuFinish && ['/engine/start','/engine/stop'].includes(url.pathname)){
    menuData.engine={...menuData.engine,state:url.pathname==='/engine/start'?'running':'stopped',restarting:false};
    screenRows({project:currentProject(),engine:menuData.engine});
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
const item=action=>$('engine-menu').querySelector('[data-action="'+action+'"]');
const labels=()=>$('engine-menu').querySelectorAll('[role="menuitem"]').map(n=>n.textContent);
for(const [state,restarting,required,label] of [['running',false,false,'엔진 실행 중'],['running',true,false,'엔진 재시작 중'],['stopped',false,false,'엔진 꺼짐'],['stopped',false,true,'엔진 꺼짐 · 엔진을 다시 켜야 합니다']]){
 data.engine.state=state;data.engine.restarting=restarting;data.engine.parent_restart_required=required;await refresh();
 assert.ok($('engine').textContent.includes(label));show();
 assert.equal($('engine-menu').querySelectorAll('[data-action="'+(state==='stopped'?'engine-start':'engine-stop')+'"]').length,1);
 $('engine-menu').hidePopover();
}
data.engine.restarting=false;data.engine.parent_restart_required=false;
data.engine.projects=[{name:'Broken <repo>',status:'unavailable',reason:'invalid config <value>'},{name:'Departing',status:'leaving',reason:'worker pending'}];
await refresh();show();
for(const text of ['Broken <repo>','맡지 못함','invalid config <value>','Departing','내보내는 중','worker pending'])assert.ok($('engine-menu').textContent.includes(text));
assert.equal($('engine-menu').querySelectorAll('repo,value').length,0);
$('engine-menu').hidePopover();
for(const [action,path,waiting] of [['engine-start','/engine/start','켜는 중…'],['engine-stop','/engine/stop','끄는 중…'],['ui-restart','/ui/restart',null]]){
 show();const button=item(action);assert.ok(button);run('menuHold=true');button.click();await flush();
 assert.equal($('engine-menu').matches(':popover-open'),false);
 assert.deepEqual(Array.from(run('menuPosts.at(-1)')),[path,null]);assert.equal(button.disabled,true);
 if(waiting){show();assert.ok(labels().includes(waiting));$('engine-menu').hidePopover();}
 run('menuRelease();menuHold=false');await flush();assert.equal(button.disabled,false);
 if(waiting)assert.equal(run('state.enginePending'),null);
}
data.engine.state='running';await refresh();
const emit=engine=>run('events.handlers.rows({data:'+JSON.stringify(JSON.stringify({project:'A',engine}))+'})');
const build={...data.engine,rebuild:{stage:'failed',head:'abc123',error:'compile failed'}};
await emit(build);await flush();const notice=$('toasts').querySelector('[data-toast-key="rebuild:engine"]');
assert.ok(notice.textContent.includes('compile failed'));await emit(build);assert.equal($('toasts').querySelector('[data-toast-key="rebuild:engine"]'),notice);
const readError={error:'bad runtime',ui_page:data.engine.ui_page,ui_style:data.engine.ui_style,ui_revision:data.engine.ui_revision};
await emit(readError);await flush();assert.ok($('engine').textContent.includes('상태 확인 불가'));show();
assert.equal(item('engine-start'),null);assert.equal(item('engine-stop'),null);$('engine-menu').hidePopover();
assert.ok(document.querySelector('tr[data-task="A/g/t"]'));assert.ok($('toasts').textContent.includes('bad runtime'));
await refresh();show();assert.ok(item('engine-stop'));$('engine-menu').hidePopover();
snapshot.engine=data.engine;
await move('/projects');run('screenRows({project:"A",counts:{...sourceViews.get("A").counts,running:2}})');await flush();
const remove=document.querySelector('[data-action="project-remove"][data-name="Alpha"]');assert.ok(remove);remove.click();await flush();
assert.ok($('project-confirm').open);assert.ok($('project-confirm').textContent.includes('실행 중 Task 2개'));
$('project-confirm').querySelector('[data-action="project-remove-cancel"]').click();await flush();
projects[0].counts.running=0;await move('/tasks?project=A&view=status');await refresh();
console.log('PASS single engine: global start/stop, status/restart notice, named unavailable/leaving reasons, removal running count, global SSE errors, UI restart');

const settings={accounts:[],models:{},roles:Object.fromEntries(['implementer','reviewer','maestro','curator','retro','checker','librarian'].map(k=>[k,[]])),telegram:{}};
const root=document.createElement('div');
for(const tab of ['accounts','roles','execution','notify']){
 root.innerHTML=V.settings(settings,tab);assert.equal(root.querySelector('.settings-exit'),null);assert.doesNotMatch(root.textContent,/엔진 끄기|UI 종료/);
 assert.deepEqual(root.querySelectorAll('.settings-nav a').map(n=>[n.getAttribute('href'),n.textContent]),[['/settings/accounts','Provider 계정'],['/settings/roles','Role·모델'],['/settings/execution','실행 설정'],['/settings/mcp','MCP'],['/settings/chat','대화'],['/settings/notify','알림'],['/settings/theme','테마'],['/settings/gestures','마우스 제스처']]);
 assert.equal(root.querySelector('.settings-nav .active').getAttribute('href'),'/settings/'+tab);
}
settings.roles_inherited={maestro:'implementer'};
root.innerHTML=V.settings(settings,'roles');
assert.equal(root.querySelectorAll('[data-role]').length,7);assert.equal(root.querySelector('[data-role="babysitter"]'),null);
for(const [name,parent] of Object.entries(settings.roles_inherited))assert.equal(root.querySelector(`[data-role="${name}"] .role-inherited`).textContent,V.roleName(parent)+' 설정을 따름');
assert.deepEqual(root.querySelectorAll('[data-table="roles"] tbody[data-role]').map(n=>n.dataset.role),['implementer','reviewer','maestro','curator','retro','checker','librarian']);
for(const name of ['curator','retro','checker','librarian']){const card=root.querySelector(`[data-role="${name}"]`);assert.equal(card.dataset.off,'true');assert.ok(card.querySelectorAll('[data-pick]').some(n=>n.dataset.pick===''&&n.textContent==='끄기'));}
assert.equal(root.querySelector('[data-role="designer"]'),null);
settings.roles.implementer=Array.from({length:8},()=>({provider:'codex',model:'sol',effort:'high'}));root.innerHTML=V.settings(settings,'roles');
assert.deepEqual(root.querySelectorAll('[data-table="roles"] tbody[data-role]').map(n=>n.dataset.role),V.roleTableOrder);assert.equal(root.querySelector('[data-role="implementer"]').querySelectorAll('tr[data-role-row]').length,8);
const attack=`<img onerror="bad()"> ' javascript:bad()`, decode=s=>s.replace(/&(?:lt|gt|quot|#39|amp);/g,x=>({'&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'",'&amp;':'&'}[x]));
const render=html=>{root.innerHTML=html;const walk=n=>{n._text=decode(n._text);for(const c of n.children)walk(c);};walk(root);assert.equal(root.querySelectorAll('img,script,[onerror],[onclick]').length,0);};
settings.roles_inherited.maestro=attack;render(V.settings(settings,'roles'));assert.equal(root.querySelector('[data-role="maestro"] .role-inherited').textContent,attack+' 설정을 따름');
run('state.snapshot.providers=[{id:"claude",name:"Claude"}]');
render(V.cacheCard({}, {error:attack}));assert.ok(root.querySelector('.error-text').textContent.includes(attack));
render(V.cacheCard({}, {since:null,rows:[{provider:'claude',model:attack,effect:null,counts:{}}]}));
assert.ok(root.querySelector('[data-cache-row]').textContent.includes(attack));
assert.equal(root.querySelector('[data-cache-row] [data-col="effect"]').textContent,'—');
console.log('PASS settings views: seven roles, optional off/shorter column, inherited labels/live-settings explanation; cache errors and model escaping');

const savedRevision=data.engine.revision,savedUIRevision=data.engine.ui_revision;data.engine.revision=attack;data.engine.ui_revision=attack;await refresh();
assert.ok($('engine').title.includes('revision '+attack+' · UI '+attack));assert.equal($('engine').querySelectorAll('img,script,[onerror],[onclick]').length,0);
data.engine.revision=savedRevision;data.engine.ui_revision=savedUIRevision;await refresh();
run('events.handlers.ui()');await run('screenBase({sources:[{project:currentProject(),snapshot:JSON.parse(JSON.stringify(menuData))}]})');await refresh();
assert.equal(run('menuReloads'),0);assert.equal($('toasts').querySelector('[data-toast-key="ui"]'),null);
settings.retro={role_set:false,every:'off',at:'09:00'};
root.innerHTML=V.settings(settings,'notify');assert.match(root.textContent,/역할 미설정/);assert.match(root.textContent,/지금 한 번 실행/);
console.log('PASS notify retro role/run labels');
