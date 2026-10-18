// Execute shipped controller and views in the shared isolated DOM/API fixture.
import assert from 'node:assert/strict';
import {document,run,flush,move} from './console_project_route_test.mjs';
const $=id=>document.getElementById(id);
assert.ok(document.querySelector('#sidebar a[href="/design"]'),'sidebar design link');
// The Goal row id is another escaped output path formerly pinned by Go text.
const hostile='" onclick="bad()><img src=x>',panel=document.createElement('div');
run('globalThis.chatTestGoal='+JSON.stringify(hostile));
panel.innerHTML=run('V.projectPanel({project:{id:"A",name:"A"},engine:{state:"running"},goals:[{id:chatTestGoal,title:chatTestGoal,total:0,done:0}]})');
const decode=s=>s.replace(/&(?:amp|lt|gt|quot|#39);/g,c=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[c]));
assert.equal(decode(panel.querySelector('tr[id]').id),'project-goal-'+hostile);
assert.equal(panel.querySelector('tr[id]').getAttribute('onclick'),null);assert.equal(panel.querySelector('img'),null);
run(`
 const toolbarFetch=fetch;
 fetch=async(path,options)=>{
  const url=new URL(path,location), reply=data=>({ok:true,status:200,json:async()=>data});
  if(url.pathname==='/api/usage')return reply({rows:url.searchParams.get('by')==='model'?[{id:'codex/sol',uncached:10,input:20,output:30,responses:4}]:[],total:{uncached:10,input:20,output:30,...(url.searchParams.get('by')==='model'?{responses:4}:{runs:2})}});
  if(url.pathname==='/api/compare')return reply({compares:[]});
  if(url.pathname==='/api/compare/report/sample')return reply({id:'sample',goal:'g',arms:[],summary:[],pairs:[],tasks:{done:0,total:0},pairs_total:0});
  if(url.pathname==='/api/settings')return reply({accounts:[],models:{},roles:{},telegram:{}});
  const response=await toolbarFetch(path,options);
  if(url.pathname==='/api/project-board'){
   const data=await response.json();data.execution={A:{contract:1,generation:1,available:true,auto_start:false}};
   return reply(data);
  }
  return response;
 };
 state.snapshot.execution={contract:1,generation:1};header(state.snapshot);
`);
function toolbar(visible=true) {
 const header=document.querySelector('header'),filters=$('filters');
 assert.equal(filters.hidden,false);
  if(!visible)assert.equal($('page-tools').hidden,true);
 assert.equal(filters,header);assert.equal(filters.parent,$('workspace'));
 assert.equal($('content-wrap').children[0],$('content'));
 for(const id of ['page-tools','page-summary','project-operations','project-filter','search']){
  assert.equal(header.contains($(id)),true,id+' missing from header');
  assert.equal(filters.contains($(id)),true,id+' missing from toolbar');
 }
}
for(const path of ['/tasks','/done']){
 await move(path);toolbar();
 assert.equal($('page-tools').parent,$('toolbar-left'));
 assert.deepEqual($('toolbar-left').children.slice(0,4).map(n=>n.id),['title','project-filter','page-tools','search']);
 assert.ok($('page-tools').querySelector(path==='/tasks'?'[data-board-view]':'[data-done-view]'));
 assert.equal($('project-filter').hidden,false);assert.equal($('search').hidden,false);
 assert.equal($('project-operations').hidden,true);
 assert.equal($('title').textContent,path==='/tasks'?'Task 보드':'완료');
}
await move('/tasks?project=A&q=Alpha');toolbar();
assert.equal($('title').textContent,'Task 보드');
assert.equal($('project-filter').value,'A');assert.equal($('search').value,'Alpha');
assert.equal($('project-operations').parent,$('toolbar-right'));
assert.equal($('project-operations').hidden,false);
assert.deepEqual($('project-operations').querySelectorAll('button').map(n=>n.textContent),['','','자동시작 OFF']);
const auto=$('project-operations').querySelector('[data-execution-action="auto"]');
assert.match(auto.getAttribute('title'),/기본 OFF.*ON 이후 새 등록만.*기존 작업 소급 시작 안 함/);
assert.equal(auto.getAttribute('aria-pressed'),'false');
// Text nodes only: target names in accessibility/title attributes remain intact.
const visibleText=node=>node.hidden?'':node.tag==='option'?'':node._text+node.children.map(visibleText).join('');
assert.doesNotMatch(visibleText(document.querySelector('header'))+visibleText($('filters')),/Alpha/);
assert.ok($('project-filter').querySelectorAll('option').some(n=>n.textContent==='Alpha'));
assert.match(auto.getAttribute('aria-label'),/Alpha/);
await run('refresh()');toolbar();assert.equal($('search').value,'Alpha');
await move('/done?project=A');toolbar();assert.equal($('project-operations').hidden,true);
await move('/projects');toolbar();
assert.equal($('page-summary').parent,$('toolbar-right'));
assert.match($('page-summary').textContent,/프로젝트 2 · Goal \d+ · 실행 \d+ · 대기 \d+/);
assert.equal($('page-tools').parent,$('toolbar-right'));assert.equal($('page-tools').querySelector('button').getAttribute('aria-label'),'Goal 추가');
await move('/usage');toolbar();
assert.equal($('page-tools').parent,$('toolbar-left'));
assert.deepEqual($('page-tools').querySelectorAll('[data-usage]').map(n=>n.textContent),['Goal별','역할별','모델별']);
assert.equal($('page-summary').parent,$('toolbar-right'));assert.match($('page-summary').textContent,/uncached 입력 10.*출력 30.*run 2/);
for(const id of ['project-filter','search'])assert.equal($(id).hidden,true);
$('page-tools').querySelector('[data-usage="model"]').click();await flush();
assert.ok($('content').querySelectorAll('th').some(n=>n.textContent==='응답 수'));assert.match($('page-summary').textContent,/응답 4/);
await move('/usage-view');toolbar();assert.ok($('page-tools').querySelector('[data-usage="model"]'));
await move('/compare');toolbar();assert.equal($('page-tools').parent,$('toolbar-right'));
assert.ok($('page-tools').querySelector('[data-action="compare-new"]'));assert.equal($('content').querySelector('[data-action="compare-new"]'),null);
const compareOpener=$('page-tools').querySelector('[data-action="compare-new"]');
await run('refresh()');await flush();
assert.equal($('page-tools').querySelector('[data-action="compare-new"]')===compareOpener,true,'background compare refresh must retain dialog opener');
assert.equal($('page-tools').contains(compareOpener),true);
for(const path of ['/compare/report/sample','/design','/settings/accounts']){await move(path);await flush();toolbar(false);}
await move('/tasks?project=A');toolbar();assert.equal($('project-operations').hidden,false);
run("state.usage='goal'");
// Keep a delayed Goal response paired with its original classification when
// a role-tab click queues a refresh during the in-flight read.
{
 await move('/usage');
 run(`
  const usageRaceFetch=fetch;
  let releaseGoalUsage,releaseStageUsage;
  fetch=async(path,options)=>{
   const url=new URL(path,location);
   if(url.pathname!=='/api/usage')return usageRaceFetch(path,options);
   const by=url.searchParams.get('by');
   await new Promise(resolve=>{if(by==='goal')releaseGoalUsage=resolve;else releaseStageUsage=resolve;});
   return {ok:true,status:200,json:async()=>({rows:[{id:by==='goal'?'goal-only':'implement',uncached:1,input:2,output:3,runs:1,failed:0}],total:{uncached:1,input:2,output:3,runs:1}})};
  };
 `);
 const content=$('content'),paint=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(content),'innerHTML'),painted=[];
 Object.defineProperty(content,'innerHTML',{configurable:true,get(){return paint.get.call(this);},set(text){paint.set.call(this,text);painted.push({heading:this.querySelector('th')?.textContent,text:this.textContent});}});
 const reading=run('refresh()');
 await flush();
 assert.equal(run('typeof releaseGoalUsage'),'function','Goal usage request was not held');
 $('page-tools').querySelector('[data-usage="stage"]').click();
 await flush();
 run('releaseGoalUsage()');
 await flush();
 assert.equal(run('typeof releaseStageUsage'),'function','role click did not queue its own request');
 assert.ok(painted.every(p=>p.heading!=='역할'||!p.text.includes('goal-only')),'Goal response appeared under a role heading');
 run('releaseStageUsage()');
 await reading;await flush();
 assert.equal(content.querySelector('th').textContent,'역할');
 assert.match(content.textContent,/구현/);
 assert.doesNotMatch(content.textContent,/goal-only/);
 assert.ok(painted.every(p=>p.heading!=='역할'||!p.text.includes('goal-only')),'mixed usage classification was painted');
 delete content.innerHTML;
 run('fetch=usageRaceFetch');
}
console.log('PASS page toolbar: actual route rendering, left/right controls on five screens, hidden design/settings/report, plain board/done titles, selected-project name only in option text, auto-start title, refresh and route round-trip');
