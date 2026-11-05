import assert from 'node:assert/strict';
import {boot,run,flush,move,$,document,rows,goals,projects,context,response,requests,apiOverrides,setExecutionControls} from './console_dom_fixture.mjs';

const number=id=>document.querySelector(`#board [data-task="${id}/g/t"] [data-col="goal"] .mono`);
const issueWarning=async(id,label,issue)=>{
 await move('/projects');document.querySelector(`[data-project="${id}"]`).click();await flush();
 const row=$('project-goal-g');
 assert.match(row.querySelector('[data-col="goal"]').textContent,new RegExp(label));
 assert.equal(row.querySelector('.warning').textContent,`⚠️ ${label} | g: main 병합됨, issue #${issue}을 닫지 못함 — 직접 닫아 주세요`);
};
for(const [i,issue] of [7,23].entries())goals[i].issue_close_failed=issue;
boot('http://fixture.invalid/tasks?view=status');await flush();
await move('/tasks?view=status');
for(const [id,prefix,name] of [['A','AL','Alpha'],['B','BE','Beta']]) {
 const label=number(id);assert.equal(label.textContent,prefix+'-1');assert.equal(label.dataset.tip,name);assert.equal(label.getAttribute('title'),name);
 label.focus();assert.equal(document.activeElement,label);
 document.querySelector(`#board [data-task="${id}/g/t"]`).click();await flush();
 assert.match($('detail-facts').querySelector('.detail-context').textContent,new RegExp(prefix+'-1'));
 $('close-detail').onclick();await flush();
}
document.querySelector('[data-column-filter="goal"]').click();await flush();
assert.deepEqual(document.querySelectorAll('.column-menu [role="option"]').map(n=>n.getAttribute('title')),['AL-1 | Alpha Goal','BE-1 | Beta Goal']);
run('closeColumnFilter()');
await move('/tasks?view=goals');
for(const [id,prefix] of [['A','AL'],['B','BE']])assert.match(document.querySelector(`[data-goal-group="${id}/g"]`).textContent,new RegExp(prefix+'-1'));

// Each source has a completed predecessor from another Goal, including one with no Goal row.
for(const [index,p] of projects.entries()) {
 const task=rows[index];task.before=['outside/end'];task.links=['outside/end'];
 rows.push({...task,goal:'outside',goal_seq:9,id:'end',seq:9,title:p.name+' predecessor',goal_title:p.name+' outside',status:'done',before:[],links:[]});
 goals[index].waits_for=[{goal:'outside',seq:9,kind:'dep'}];
}
await move('/tasks?view=graph');
for(const [id,prefix] of [['A','AL'],['B','BE']]) {
 const group=document.querySelector(`[data-graph-goal="${id}/g"]`);
 assert.match(group.querySelector('.outside').textContent,new RegExp(prefix+'-9 · T-9'));
 assert.equal(group.querySelector('.goal-wait').textContent,'선행 '+prefix+'-9');
}
console.log('PASS prefix labels: status cells, Goal groups, Task detail, column filter, graph external nodes and waits use each row source');
await issueWarning('A','AL-1',7);await issueWarning('B','BE-1',23);

setExecutionControls({A:{generation:1,available:true},B:{generation:1,available:true}});
boot('http://fixture.invalid/tasks?project=B&view=goals');await flush();
run('sourceViews.get("B").goals.forEach(g=>{delete g.project;g.priority=1});goalBoard()');
document.querySelector('[data-priority-panel]').click();await flush();
assert.match($('page-detail-body').textContent,/BE-1/);
await move('/task/g/t?source=B&from=tasks&project=B&view=goals');
document.querySelector('[data-detail-tab="goal"]').click();await flush();
assert.match($('goal-data').querySelector('h2').textContent,/BE-1/);
await move('/done?view=tasks');
for(const [id,label] of [['A','AL-1'],['B','BE-1']])assert.equal(document.querySelector(`.done-table [data-task="${id}/g/t"] [data-col="goal"] .mono`).textContent,label);
const usageMeasure={recorded:1,confirmed:1,confirmed_n:1};
const usageAggregate={tokens:Object.fromEntries(['input','uncached','cached','output','write','write_5m','write_1h','input_output'].map(k=>[k,usageMeasure])),hit:1,reuse:1,hit_input:1,hit_cached:1,reuse_sum:1,coverage:{total:1,hit_n:1,hit_m:1,reuse_n:1,reuse_m:1}};
apiOverrides.set('/api/usage',{available:true,home_available:true,by:'goal',from:'2026-01-01T00:00:00Z',to:'2026-01-02T00:00:00Z',zone:'UTC',rows:[{...usageAggregate,key:'A/g'}],total:usageAggregate,facets:{},goals:{'A/g':{seq:1,title:'Alpha Goal'}},quotas:[]});
await move('/usage?by=goal');assert.match(document.querySelector('.usage-analysis-table tbody').textContent,/AL-1/);
apiOverrides.set('/api/compare/report/prefix',{id:'prefix',goal:'c',goal_seq:2,arms:[],summary:[],pairs:[{pair:1,source:'outside/end',source_seq:{goal:9,task:9},source_title:'predecessor',arms:{}}],tasks:{total:0,done:0},pairs_total:1});
await move('/compare/report/prefix');assert.match(document.querySelector('.detail-context').textContent,/AL-2/);assert.match(document.querySelector('[data-task="outside/end"]').textContent,/AL-9\/T-9/);
console.log('PASS prefix local views: source-less priority rows, Goal overview, done table, startup usage and comparison labels retain their operation source');

// Unregistered sources and a list entry without a prefix both retain the display default.
delete projects[1].prefix;
boot('http://fixture.invalid/tasks?view=status');await flush();
assert.equal(number('B').textContent,'G-1');
await issueWarning('B','G-1',23);
projects[1].prefix='BE';
boot('http://fixture.invalid/tasks?view=status');await flush();

await move('/projects');
const prefixAction=()=>document.querySelector('[data-action="project-prefix"][data-name="Alpha"]');
let opener=prefixAction().closest('.project-row-menu').querySelector('[data-action="project-menu"]');
opener.click();await flush();
assert.equal(prefixAction().textContent,'Goal 접두 수정');prefixAction().click();await flush();
assert.equal($('project-dialog').open,true);assert.equal($('project-prefix').value,'AL');assert.equal(document.activeElement,$('project-prefix'));
assert.equal($('project-prefix').getAttribute('aria-label'),'Goal 접두');
assert.match($('project-dialog').textContent,/대문자 1~3자 · T 제외 · 다른 프로젝트와 겹칠 수 없음/);
const originalFetch=context.fetch;
let prefixPosts=0;
context.fetch=async(path,options={})=>{
 if(new URL(path,'http://fixture.invalid').pathname==='/project/prefix') {
  prefixPosts++;const body=JSON.parse(options.body);assert.deepEqual(body,{name:'Alpha',prefix:'XY'});
  projects[0].prefix='XY';return response({output:'접두: AL → XY'});
 }
 return originalFetch(path,options);
};
$('project-prefix').value='XY';const before= requests.filter(path=>path==='/api/projects').length;
$('project-dialog').querySelector('[data-action="project-submit"]').click();
$('project-dialog')?.querySelector('[data-action="project-submit"]')?.click();await flush();
assert.equal(prefixPosts,1);assert.equal($('project-dialog')===null,true,'success removes the dialog');
assert.ok(requests.filter(path=>path==='/api/projects').length>before);
await move('/tasks?view=status');assert.equal(number('A').textContent,'XY-1');assert.equal(number('B').textContent,'BE-1');
console.log('PASS prefix edit: real row menu opens current value, duplicate submit sends once, project reread changes the board number');
await issueWarning('A','XY-1',7);await issueWarning('B','BE-1',23);
console.log('PASS issue close warnings: source prefixes match the Goal row, missing prefix uses G and project reread updates cached Goal warnings');

await move('/projects');
const alpha=document.querySelector('[data-project="A"]');alpha.click();await flush();
document.querySelector('[data-project-tab="overview"]').click();await flush();
const facts=$('page-detail-body').querySelector('.overview-values'),labels=facts.querySelectorAll('dt'),values=facts.querySelectorAll('dd');
assert.equal(values[labels.findIndex(n=>n.textContent==='Goal 접두')].textContent,'XY');
projects[0].busy='실행 중';run('state.projects.find(p=>p.id==="A").busy="실행 중"');await move('/projects');
assert.equal(prefixAction().hasAttribute('disabled'),false);
opener=prefixAction().closest('.project-row-menu').querySelector('[data-action="project-menu"]');opener.click();prefixAction().click();await flush();
let failures=0;
context.fetch=async(path,options={})=>{
 if(new URL(path,'http://fixture.invalid').pathname==='/project/prefix') {
  failures++;assert.deepEqual(JSON.parse(options.body),{name:'Alpha',prefix:'BE'});
  return {ok:false,status:400,json:async()=>({error:'Beta 프로젝트가 쓰는 접두입니다.'}),text:async()=>JSON.stringify({error:'Beta 프로젝트가 쓰는 접두입니다.'})};
 }
 return originalFetch(path,options);
};
$('project-prefix').value='BE';$('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
assert.equal(failures,1);assert.equal($('project-dialog').open,true);assert.equal($('project-prefix').value,'BE');assert.match($('project-error').textContent,/Beta 프로젝트가 쓰는 접두입니다\./);
assert.notEqual($('project-prefix').disabled,true);assert.equal(projects[0].prefix,'XY');
$('project-dialog').querySelector('[data-action="project-cancel"]').click();await flush();assert.equal(document.activeElement===opener,true,'cancel returns focus');
context.fetch=originalFetch;
console.log('PASS prefix overview and rejection: current prefix shown, busy project may edit, HTTP 400 keeps dialog/input/server reason and cancel returns focus');
