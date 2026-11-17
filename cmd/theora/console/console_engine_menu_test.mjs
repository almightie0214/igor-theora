// Shipped console's single engine actions with an isolated HTTP boundary.
import assert from 'node:assert/strict';
import {document,boot,run,flush,move,V,projects,snapshot} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id);
snapshot.engine={...snapshot.engine,state:'running',rebuild:{stage:'ready',head:'initial'},projects:[{path:projects[0].path,status:'running'}]};
boot('http://fixture.invalid/tasks?project=A&view=status');await flush();
assert.equal($('engine').querySelector('.eng-label').textContent,'엔진 재시작 대기 중');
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
    screenRows({source:currentProject(),engine:menuData.engine});
   }
   return {ok:true,status:200,text:async()=>'{}'};
  }
  return menuFetch(path,options);
 };
 location.reload=()=>menuReloads++;
`);
const data=run('menuData');
const refresh=()=>run('events.handlers.rows({data:JSON.stringify({source:currentProject(),engine:menuData.engine,execution:menuData.execution})});refreshOnce()');
const show=()=>{$('engine').click();assert.ok($('engine-menu').open);};
const item=action=>$('engine-menu').querySelector('[data-action="'+action+'"]');
const labels=()=>$('engine-menu').querySelectorAll('[data-shell-role="menuitem"]').map(n=>n.textContent);
{
 const stop=item('engine-stop'),restart=item('ui-restart');
 assert.equal(stop.tag,'wa-button');assert.equal(stop.variant,'danger');
 stop.disabled=true;show();await flush();assert.equal(document.activeElement,restart,'first focus skips a disabled host');
 const key=key=>$('engine-menu').dispatchEvent({type:'keydown',target:document.activeElement,key,preventDefault(){this.defaultPrevented=true;}});
 for(const name of ['ArrowDown','ArrowUp','Home','End']){key(name);assert.equal(document.activeElement,restart,'skip disabled: '+name);}
 stop.disabled=false;key('Home');assert.equal(document.activeElement,stop);key('ArrowDown');assert.equal(document.activeElement,restart);key('End');assert.equal(document.activeElement,restart);
 key('Escape');await flush();assert.equal($('engine-menu').open,false);assert.equal(document.activeElement,$('engine'));
 for(const name of ['engine','language']){
  const trigger=$(name),menu=$(name+'-menu');
  for(const close of ['trigger','escape']){
   trigger.click();await flush();assert.ok(menu.open);assert.equal(trigger.getAttribute('aria-expanded'),'true');
   if(name==='language'){
    const options=menu.querySelectorAll('[data-language]'),key=value=>menu.dispatchEvent({type:'keydown',target:document.activeElement,key:value,preventDefault(){}});
    assert.equal(options.length,5);assert.ok(options.every(option=>option.tag==='wa-button'));
    assert.equal(document.activeElement,menu.querySelector('[aria-checked="true"]'));
    for(const [value,index] of [['End',4],['ArrowDown',0],['ArrowUp',4],['Home',0]]){key(value);assert.equal(document.activeElement,options[index]);}
   }
   if(close==='trigger')trigger.click();else menu.dispatchEvent({type:'keydown',target:document.activeElement,key:'Escape',preventDefault(){}});
   await flush();assert.equal(menu.open,false);assert.equal(trigger.getAttribute('aria-expanded'),'false');assert.equal(document.activeElement,trigger);
  }
 }
 const draft=document.createElement('textarea');draft.value='keep draft';$('content').append(draft);draft.focus();draft.setSelectionRange(2,6,'backward');
 for(const accept of [false,true]){
  $('language').click();await flush();$('language-menu').querySelector('[data-language="en"]').click();await flush();
  const dialog=$('language-confirm');assert.ok(dialog?.open);assert.equal(dialog.tag,'wa-dialog');assert.equal(document.body.inert,false,'custom modal must not inherit body inert');
  dialog.querySelector('[data-action="dialog-'+(accept?'confirm':'cancel')+'"]').click();await flush();
  assert.equal($('language-confirm'),null);assert.equal(draft.value,'keep draft');assert.equal(run('menuReloads'),accept?1:0);
 }
 draft.remove();run('menuReloads=0');
 console.log('PASS header engine/language menus: invoker toggle, current language focus, five WA options, Arrow/Home/End, Esc and focus return; language dirty WA dialog cancel/confirm');
}
await move('/projects');document.querySelector('[data-project="A"]').click();await flush();
const ready={stage:'ready',head:'candidate'};
for(const [update,label] of [
 [{rebuild:null},'엔진 실행 중'],[{rebuild:ready},'엔진 재시작 대기 중'],
 [{rebuild:ready,restarting:true},'엔진 재시작 중'],[{rebuild:null},'엔진 실행 중'],
 [{rebuild:{stage:'building'}},'엔진 실행 중'],[{rebuild:{stage:'failed',head:'abc',error:'compile'}},'엔진 실행 중'],
 [{rebuild:ready,state:undefined,error:'unreadable'},'상태 확인 불가'],
 [{rebuild:ready,state:'stopped',restarting:true},'엔진 꺼짐'],
 [{rebuild:ready,state:'stopped',parent_restart_required:true},'엔진 꺼짐 · 엔진을 다시 켜야 합니다']
]){
 Object.assign(data.engine,{state:'running',restarting:false,parent_restart_required:false,error:''},update);await refresh();
 assert.equal($('engine').querySelector('.eng-label').textContent,label);
 assert.equal($('engine').getAttribute('aria-label'),'엔진 상태 · '+label);
 assert.equal(document.querySelector('[data-project="A"]').closest('tr').querySelector('[data-col="engine"] small').textContent,label);
 assert.equal($('page-detail-heading').querySelector('.badge').textContent,label);
 show();
 for(const action of ['engine-start','engine-stop'])assert.equal(!!item(action),!data.engine.error && action===(data.engine.state==='stopped'?'engine-start':'engine-stop'));
 $('engine-menu').hide();
}
Object.assign(data.engine,{state:'running',restarting:false,parent_restart_required:false,error:'',rebuild:ready});
snapshot.engine=data.engine;
for(let i=0;i<2;i++){
 await run('events.handlers.base({data:JSON.stringify({sources:[{project:"A",current:true,snapshot:menuData}]})})');await flush();
 assert.equal($('engine').querySelector('.eng-label').textContent,'엔진 재시작 대기 중');
 assert.equal($('page-detail-heading').querySelector('.badge').textContent,'엔진 재시작 대기 중');
}
for(const [status,label] of [['unavailable','맡지 못함'],['leaving','내보내는 중']]){
 data.engine.projects=[{path:projects[0].path,status,reason:'member reason'}];await refresh();
 const cell=document.querySelector('[data-project="A"]').closest('tr').querySelector('[data-col="engine"]');
 assert.equal(cell.querySelector('small').textContent,label);assert.ok(cell.textContent.includes('member reason'));
}
await move('/tasks?project=A&view=status');
{
 const since=new Date(Date.now()-17*60000).toISOString();
 const observation={background:[{stage:'wiki',run:366,since}],switch_waits:[{stage:'wiki',run:366},{task:'g/t',stage:'gate'}]};
 const workLines=()=>$('engine-menu').querySelectorAll('.menu-label');
 const workLabel=()=>$('engine').querySelector('.eng-work');
 data.engine.projects=[{name:'Alpha',status:'running',observation}];
 for(const rebuild of [null,{stage:'building'},ready]) {
  Object.assign(data.engine,{state:'running',restarting:false,error:'',rebuild});await refresh();
  const label=rebuild===ready?'엔진 재시작 대기 중':'엔진 실행 중';
  assert.equal($('engine').querySelector('.eng-label').textContent,label);
  assert.equal(workLabel().textContent,'· 사서');
  assert.equal($('engine').getAttribute('aria-label'),'엔진 상태 · '+label+' · 사서');
  show();assert.deepEqual(workLines().map(n=>n.textContent),['사서 · run 366 · '+V.relative(since),...(rebuild===ready?['교체 대기 · 사서 run 366, g/t Gate 기다리는 중']:[])]);
  assert.equal($('engine-menu').children[0],item('engine-stop'));
  $('engine-menu').hide();
 }
 for(const patch of [{state:'stopped'},{restarting:true},{error:'unreadable'},{state:undefined,error:'unreadable'}]) {
  Object.assign(data.engine,{state:'running',restarting:false,error:'',rebuild:ready},patch);await refresh();show();
  assert.equal(workLabel(),null);assert.equal(workLines().length,0);$('engine-menu').hide();
 }
 Object.assign(data.engine,{state:'running',restarting:false,error:'',rebuild:ready});
 const longName='Project<repo>'+('無空白'.repeat(30)),task='g/'+('task-id'.repeat(15));
 observation.switch_waits=[{stage:'wiki',run:366},{task,stage:'gate'},{stage:'build'}];
 data.engine.projects=[{name:longName,status:'running',observation},{name:'Beta',status:'running',observation:{background:[{stage:'wiki',run:367},{stage:'check',run:368}]}},{name:'Ignored',status:'leaving',observation:{background:[{stage:'retro',run:369}]}}];
 await refresh();show();
 assert.equal(workLabel().textContent,'· 사서, 착륙 확인');
 assert.deepEqual(workLines().slice(0,4).map(n=>n.textContent),[
  longName+' · 사서 · run 366 · '+V.relative(since),
  longName+' · 교체 대기 · 사서 run 366, '+task+' Gate, 빌드 기다리는 중',
  'Beta · 사서 · run 367','Beta · 착륙 확인 · run 368'
 ]);
 for(const line of workLines().slice(0,4)) {
  assert.equal(line.classList.contains('clip'),false);assert.equal(line.querySelector('.clip'),null);
  assert.equal(line.getAttribute('title'),null);assert.equal(line.getAttribute('data-tip'),null);
 }
 assert.equal($('engine-menu').querySelector('repo'),null);$('engine-menu').hide();
 run('window.innerWidth=390');$('filters').clientWidth=390;$('filters').bounds={width:390};
 for(const id of ['language','theme'])$(id).bounds={width:28};
 run('fitToolbar()');
 for(const id of ['language','theme'])assert.ok($('toolbar-menu').contains($(id)));
 assert.equal($('toolbar-menu').contains($('engine')),false);assert.ok($('filters').contains(workLabel()));
 run('window.innerWidth=1400;resetToolbar()');$('filters').clientWidth=1400;$('filters').bounds={width:1400};
 data.engine.projects=[{name:'Alpha',status:'running',observation:{}}];await refresh();
 assert.equal(workLabel(),null);assert.equal(workLines().length,0);
 data.engine.projects=[{name:'Alpha',status:'running',observation:{background:['card_sync','issue','retro','check','grade','wiki','goal_review','curate'].map(stage=>({stage}))}}];await refresh();show();
 assert.deepEqual(workLines().map(n=>n.textContent),['회고 카드 동기화','Goal issue 사본','회고','착륙 확인','심판','사서','Goal 최종 검토','정리']);
 $('engine-menu').hide();
 console.log('PASS background observation: state gating, ready switch waits, full escaped menu text, optional run/time, deduplicated header names/aria, phone folds language/theme but keeps engine');
}
data.engine.projects=[{name:'Broken <repo>',status:'unavailable',reason:'invalid config <value>'},{name:'Departing',status:'leaving',reason:'worker pending'}];
await refresh();show();
for(const text of ['Broken <repo>','맡지 못함','invalid config <value>','Departing','내보내는 중','worker pending'])assert.ok($('engine-menu').textContent.includes(text));
assert.equal($('engine-menu').querySelectorAll('repo,value').length,0);
$('engine-menu').hide();
data.engine.projects.push({name:'Alpha',status:'running',observation:{background:[{stage:'wiki',run:366}]}});
data.engine.state='stopped';await refresh();
for(const [action,path,waiting] of [['engine-start','/engine/start','켜는 중…'],['engine-stop','/engine/stop','끄는 중…'],['ui-restart','/ui/restart',null]]){
 if(action==='engine-stop'){Object.assign(data.engine,{state:'running',rebuild:ready});await refresh();}
 show();const button=item(action);assert.ok(button);run('menuHold=true');button.click();await flush();
 assert.equal($('engine-menu').open,false);
 assert.deepEqual(Array.from(run('menuPosts.at(-1)')),[path,null]);assert.equal(button.disabled,true);
 if(waiting){assert.equal($('engine').querySelector('.eng-label').textContent,waiting);assert.equal($('engine').querySelector('.eng-work'),null);show();assert.ok(labels().includes(waiting));$('engine-menu').hide();}
 run('menuRelease();menuHold=false');await flush();assert.equal(button.disabled,false);
 if(waiting)assert.equal(run('state.enginePending'),null);
}
data.engine.state='running';await refresh();
const emit=engine=>run('events.handlers.rows({data:'+JSON.stringify(JSON.stringify({source:'A',engine}))+'})');
const build={...data.engine,rebuild:{stage:'failed',head:'abc123',error:'compile failed'}};
await emit(build);await flush();const notice=$('toasts').querySelector('[data-toast-key="rebuild:engine"]');
assert.ok(notice.textContent.includes('compile failed'));await emit(build);assert.equal($('toasts').querySelector('[data-toast-key="rebuild:engine"]'),notice);
const readError={error:'bad runtime',ui_page:data.engine.ui_page,ui_style:data.engine.ui_style,ui_revision:data.engine.ui_revision};
await emit(readError);await flush();assert.ok($('engine').textContent.includes('상태 확인 불가'));show();
assert.equal(item('engine-start'),null);assert.equal(item('engine-stop'),null);$('engine-menu').hide();
assert.ok(document.querySelector('tr[data-task="A/g/t"]'));assert.ok($('toasts').textContent.includes('bad runtime'));
await refresh();show();assert.ok(item('engine-stop'));$('engine-menu').hide();
snapshot.engine=data.engine;
await move('/projects');run('screenRows({source:"A",counts:{...sourceViews.get("A").counts,running:2}})');await flush();
const remove=document.querySelector('[data-action="project-remove"][data-name="Alpha"]');assert.ok(remove);remove.click();await flush();
assert.ok($('project-confirm').open);assert.ok($('project-confirm').textContent.includes('실행 중 Task 2개'));
$('project-confirm').querySelector('[data-action="project-remove-cancel"]').click();await flush();
projects[0].counts.running=0;await move('/tasks?project=A&view=status');await refresh();
console.log('PASS single engine: ready first/reconnect base, running/waiting/restarting transitions and precedence across header/project table/detail, waiting stop, named unavailable/leaving reasons, removal running count, global SSE errors, UI restart');

const settings={accounts:[],models:{},roles:Object.fromEntries(['implementer','reviewer','curator','retro','checker','librarian'].map(k=>[k,[]]))};
const root=document.createElement('div');
for(const tab of ['accounts','roles','execution','notify']){
 root.innerHTML=V.settings(settings,tab);assert.equal(root.querySelector('.settings-exit'),null);assert.doesNotMatch(root.textContent,/엔진 끄기|UI 종료/);
 assert.deepEqual(root.querySelectorAll('.settings-nav a').map(n=>[n.getAttribute('href'),n.textContent]),[['/settings/accounts','Provider 계정'],['/settings/roles','Role·모델'],['/settings/execution','실행 설정'],['/settings/mcp','MCP'],['/settings/chat','대화'],['/settings/notify','알림'],['/settings/theme','테마'],['/settings/gestures','마우스 제스처']]);
 assert.equal(root.querySelector('.settings-nav .active').getAttribute('href'),'/settings/'+tab);
}
settings.roles_inherited={};
root.innerHTML=V.settings(settings,'roles');
assert.equal(root.querySelectorAll('[data-role]').length,6);assert.equal(root.querySelector('[data-role="babysitter"]'),null);
assert.deepEqual(root.querySelectorAll('[data-table="roles"] tbody[data-role]').map(n=>n.dataset.role),['implementer','reviewer','curator','retro','checker','librarian']);
for(const name of ['curator','retro','checker','librarian']){const card=root.querySelector(`[data-role="${name}"]`);assert.equal(card.dataset.off,'true');assert.ok(card.querySelectorAll('[data-pick]').some(n=>n.dataset.pick===''&&n.textContent==='끄기'));}
assert.equal(root.querySelector('[data-role="designer"]'),null);
settings.roles.implementer=Array.from({length:8},()=>({provider:'codex',model:'sol',effort:'high'}));root.innerHTML=V.settings(settings,'roles');
assert.deepEqual(root.querySelectorAll('[data-table="roles"] tbody[data-role]').map(n=>n.dataset.role),V.roleTableOrder);assert.equal(root.querySelector('[data-role="implementer"]').querySelectorAll('tr[data-role-row]').length,8);
const attack=`<img onerror="bad()"> ' javascript:bad()`, decode=s=>s.replace(/&(?:lt|gt|quot|#39|amp);/g,x=>({'&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'",'&amp;':'&'}[x]));
const render=html=>{root.innerHTML=html;const walk=n=>{n._text=decode(n._text);for(const c of n.children)walk(c);};walk(root);assert.equal(root.querySelectorAll('img,script,[onerror],[onclick]').length,0);};
run('state.snapshot.providers=[{id:"claude",name:"Claude"}]');
render(V.cacheCard({}, {error:attack}));assert.ok(root.querySelector('.error-text').textContent.includes(attack));
render(V.cacheCard({}, {since:null,rows:[{provider:'claude',model:attack,effect:null,counts:{}}]}));
assert.ok(root.querySelector('[data-cache-row]').textContent.includes(attack));
assert.equal(root.querySelector('[data-cache-row] [data-col="effect"]').textContent,'—');
console.log('PASS settings views: six roles, optional off/shorter column, live-settings explanation; cache errors and model escaping');

const savedRevision=data.engine.revision,savedUIRevision=data.engine.ui_revision;data.engine.revision=attack;data.engine.ui_revision=attack;await refresh();
assert.ok($('engine').title.includes('revision '+attack+' · UI '+attack));assert.equal($('engine').querySelectorAll('img,script,[onerror],[onclick]').length,0);
data.engine.revision=savedRevision;data.engine.ui_revision=savedUIRevision;await refresh();
run('events.handlers.ui()');await run('screenBase({sources:[{project:currentProject(),snapshot:JSON.parse(JSON.stringify(menuData))}]})');await refresh();
assert.equal(run('menuReloads'),0);assert.equal($('toasts').querySelector('[data-toast-key="ui"]'),null);
settings.retro={role_set:false,every:'off',at:'09:00'};
root.innerHTML=V.settings(settings,'notify');assert.match(root.textContent,/역할 미설정/);assert.match(root.textContent,/지금 한 번 실행/);
console.log('PASS notify retro role/run labels');
