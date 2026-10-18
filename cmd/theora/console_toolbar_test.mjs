// Execute shipped controller and views in the shared isolated DOM/API fixture.
import assert from 'node:assert/strict';
import {document,run,flush,move,V} from './console_project_route_test.mjs';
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
  if(url.pathname==='/api/usage')return reply({rows:[{id:'g',uncached:10,input:20,output:30,runs:2,failed:0,jev:'$1'}],total:{uncached:10,input:20,output:30,runs:2,jev:'$1'},judge:{name:'Jev',status:'정상',url:'https://typesafe.invalid',today:{requests:1,input:2,output:3,cost:'$1'},month:{requests:2,input:4,output:6,cost:'$2'},all:{requests:3,input:6,output:9,cost:'$3'}}});
  if(url.pathname==='/api/compare')return reply({compares:[{id:'sample',arms:[{name:'a',provider:'codex',model:'m'}],pairs:2,tasks:{done:1,total:4},summary:[{arm:'a',passed:1,n:2}]}]});
  if(url.pathname==='/api/compare/report/sample')return reply({id:'sample',goal:'g',arms:[{name:'a',provider:'codex',model:'m'}],summary:[{arm:'a',n:2,passed:1,r1_passed:1,r1_pass_rate:0.5,rounds_mean:1.5,implement_uncached:12000,implement_output:3000,wall_mean_min:4.5,findings:7}],pairs:[{pair:1,source:'g/t',source_title:'<img src=x onerror=bad> \"',source_seq:{goal:7,task:71},arms:{a:{task:'p1-a',finished:true,outcome:'passed',rounds:2,implement_uncached:12000,implement_output:3000,wall_min:4.5}}}],tasks:{done:1,total:2},pairs_total:1});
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
await move('/compare');toolbar();assert.equal($('page-tools').parent,$('toolbar-right'));
assert.ok($('page-tools').querySelector('[data-action="compare-new"]'));assert.equal($('content').querySelector('[data-action="compare-new"]'),null);
const compareOpener=$('page-tools').querySelector('[data-action="compare-new"]');
await run('refresh()');await flush();
assert.equal($('page-tools').querySelector('[data-action="compare-new"]')===compareOpener,true,'background compare refresh must retain dialog opener');
assert.equal($('page-tools').contains(compareOpener),true);
for(const path of ['/compare/report/sample','/design','/settings/accounts']){await move(path);await flush();toolbar(false);}
await move('/tasks?project=A');toolbar();assert.equal($('project-operations').hidden,false);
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

await move('/compare');
assert.deepEqual($('content').querySelectorAll('th').map(n=>n.textContent),['비교','arm','쌍','진행','결과']);
assert.match($('content').textContent,/sample.*codex\/m.*2.*전체 4 \/ 완료 1.*1\/2/);
$('content').querySelector('tr[data-compare]').click();await flush();
assert.equal(run('route'),'/compare/report/sample');
assert.deepEqual($('content').querySelectorAll('table')[0].querySelectorAll('th').map(n=>n.textContent),['arm','시도','passed','r1 PASS','라운드 평균','impl uncached','impl output','wall 평균','findings']);
const summaryCells=$('content').querySelectorAll('table')[0].querySelectorAll('tbody td').map(n=>n.textContent);
assert.deepEqual(summaryCells,['a','2','1','1/2 (50.0%)','1.5','12000','3000','4.5m','7']);
for(const text of ['20쌍 이상','15%p 이내','비용 절반 이하','G-7/T-71','검토 2회차','12.0k/3.0k','4.5m'])assert.ok($('content').textContent.includes(text),text);
assert.equal($('content').querySelector('img'),null);assert.ok($('content').textContent.includes('<img src=x onerror=bad> "'));
for(const [action,label] of [['goal-start','시작 중…'],['goal-stop','종료 중…']]) {
 run('state.goalPending='+JSON.stringify({goal:'g',action})+';paintCompare()');
 const b=$('content').querySelector('[data-action="'+action+'"]');assert.ok(b.hasAttribute('disabled'));assert.equal(b.getAttribute('aria-busy'),'true');assert.match(b.textContent,new RegExp(label));
}
run('state.goalPending=null;state.usage="goal"');await move('/usage');
assert.ok($('content').querySelectorAll('th').some(n=>n.textContent==='Jev (추정)'));
for(const text of ['오늘 (UTC)','이번 달 (UTC)','전체','비용 (추정)'])assert.ok($('judge-usage').textContent.includes(text));
console.log('PASS comparison list/report headers, summary/cell formats, escaped source, rules, row navigation/pending; Jev usage table');

{
 const root=document.createElement('div'),hostile='<img src=x onerror="bad"> \"',url='https://typesafe.invalid/?q=\" onclick=\"bad';
 const j={name:hostile,status:hostile,cap:hostile,url,today:{requests:1,input:2,output:3,cost:hostile},month:{requests:1,input:2,output:3,cost:hostile},all:{requests:1,input:2,output:3,cost:hostile}};
 for(const html of [V.judgeLine(j),V.judgeUsage(j)]){root.innerHTML=html;assert.equal(root.querySelector('img'),null);assert.equal(root.querySelector('[onclick]'),null);assert.ok(root.textContent.includes(hostile));assert.equal(root.querySelector('a').getAttribute('href'),url);assert.equal(root.querySelector('a').getAttribute('rel'),'noopener noreferrer');}
 root.innerHTML=V.usage({rows:[{id:'g',uncached:0,input:0,output:0,runs:0,failed:0,jev:hostile}],total:{jev:hostile}});assert.equal(root.querySelector('img'),null);assert.ok(root.textContent.includes(hostile));
}
