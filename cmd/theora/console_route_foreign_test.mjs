import assert from 'node:assert/strict';
import {run,flush,move,$,document,body,rows,goals,projects,row,push,writes,engines,snapshot,executionControls} from './console_dom_fixture.mjs';

await move('/task/g/t?project=B');assert.equal(run('state.selected'),'A/g/t');assert.ok($('task-compose'));assert.match($('detail-heading').textContent,/Alpha Task/);
await run("detailTab('goal')");await flush();assert.equal(document.querySelector('#detail [data-action="run-until"]'),null);
$('task-message').value='current message';
for(const action of ['answer','tell','grant']) {
 await run(`sendAction('${action}',{dataset:{}})`);const write=writes.at(-1);
 assert.equal(write.url.pathname,'/task/'+action);assert.equal(write.url.searchParams.get('project'),'A');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');
}
for(const [source,expected] of [['A','A'],['B','B']]) {
 for(const action of ['goal-start','goal-stop']) {
  await run(`sendAction('${action}',{dataset:{goal:'g',source:'${source}'}})`);const write=writes.at(-1);
  assert.equal(write.url.pathname,'/run/goal');assert.equal(write.url.searchParams.get('project'),expected);assert.equal(JSON.parse(write.options.body).goal,'g');
 }
}
await run("sendAction('goal-start',{dataset:{goal:'g'}})");assert.equal(writes.at(-1).url.searchParams.has('project'),false);
// The foreign row is ready, the state where the startup project draws run-until, so a leaked control would show here.
await move('/tasks?project=&view=status');await flush();
rows[1].status='ready';rows[1].blocked_reason='';await push();
const foreignRow=document.querySelector('#board tr[data-task="B/g/t"]');
assert.ok(foreignRow,'the foreign board row is missing');
assert.equal(document.querySelector('#board tr[data-task="A/g/t"] [data-action="run-until"]'),null);
assert.equal(foreignRow.querySelector('[data-action="run-until"]'),null,'the startup project run scope was offered on another project row');
assert.equal(foreignRow.getAttribute('aria-label').includes('Beta'),true,'a whole-project row did not name its project');
executionControls.B={contract:1,generation:0,available:true,auto_start:false};
rows[1].execution={selected:false,active:false,generation:0};rows[1].execution_control={...executionControls.B};
globalThis.fetch=async(path,options)=>{
 const url=new URL(path,'http://fixture.invalid');writes.push({url,options});
 return {ok:true,status:200,json:async()=>({project:'B',accepted:true,generation:0,control:{...executionControls.B}})};
};
rows[1].status='blocked';rows[1].blocked_reason='budget_exhausted: fixture';await push();
const rowStart=document.querySelector('#board tr[data-task="B/g/t"] [data-action="task-execution"]');assert.ok(rowStart);
rowStart.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/execution');assert.equal(write.url.searchParams.get('project'),'B');assert.deepEqual(JSON.parse(write.options.body),{project:'B',scope:'task',action:'restart',target:'g/t',expected_generation:0});}
await move('/tasks?project=A');await flush();
assert.equal(document.querySelector('#board tr[data-task="A/g/t"] .row-project'),null,'a one-project row repeated its project');
await move('/task/g/t?source=B');const before=writes.length;
assert.equal(document.querySelector('#detail [data-action="run-until"]'),null,'the startup project run scope was offered for another project');
assert.equal(document.querySelector('#detail [data-action="task-execution"]').getAttribute('data-app-label'),'다시 시작');
$('task-message').value='';rows[1].status='running';rows[1].stage='implement';rows[1].blocked_reason='';await push();
const tell=$('task-compose').querySelector('[data-action="tell"]');assert.equal(tell.hidden,false,'the running foreign detail hid its instruction action');
$('task-message').value='please instruct';tell.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/tell');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');assert.equal(new URLSearchParams(write.options.body).get('text'),'please instruct');}
rows[1].status='blocked';rows[1].stage='';rows[1].blocked_reason='needs_input: fixture';await push();
const answer=$('task-compose').querySelector('[data-action="answer"]');assert.equal(answer.hidden,false,'the needs-input foreign detail hid its answer action');
$('task-message').value='the answer';answer.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/answer');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('text'),'the answer');}
rows[1].blocked_reason='budget_exhausted: fixture';await push();
const grant=$('task-compose').querySelector('[data-action="grant"]');assert.equal(grant.hidden,false,'the budget-blocked foreign detail hid its approval action');
$('task-message').value='need budget';grant.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/grant');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('reason'),'need budget');}
$('task-message').value='';
document.querySelector('#detail [data-action="task-execution"]').click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/execution');assert.equal(write.url.searchParams.get('project'),'B');assert.deepEqual(JSON.parse(write.options.body),{project:'B',scope:'task',action:'restart',target:'g/t',expected_generation:0});}
await run("detailTab('goal')");await flush();
$('close-reason').value='done here';
document.querySelector('#detail [data-action="goal-close"]').click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/goal/close');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('reason'),'done here');}
assert.equal(writes.length,before+5);
$('raw').onclick();await flush();assert.equal($('detail-log').textContent,'raw B');
await move('/projects');assert.equal(document.querySelectorAll('.project-table a').length,2);assert.equal(document.querySelectorAll('[data-project]').length,2);
assert.doesNotMatch($('content').textContent,/운영 대상|읽기 전용/);
await run("post('/settings/cache',{claude_ttl:'1h'})");assert.equal(writes.at(-1).url.pathname,'/settings/cache');assert.equal(writes.at(-1).url.searchParams.has('project'),false);
assert.ok(document.querySelector('.project-table a').href.includes('/tasks?project=A'));
document.querySelectorAll('[data-project]')[0].click();document.querySelector('[data-project-tab="overview"]').click();assert.match($('page-detail-body').textContent,/main/);document.querySelector('[data-project-tab="goals"]').click();
document.querySelectorAll('[data-project]')[1].click();assert.match($('page-detail-body').textContent,/Beta/);
const designLink=document.querySelector('[data-goal-open]');assert.equal(designLink.dataset.goalOpen,'B/g/t');designLink.click();await flush();
assert.equal(run('state.selected'),'B/g/t');assert.equal(run('state.detailTab'),'goal');assert.ok(document.querySelector('#detail [data-action="goal-close"]'));
assert.equal($('quota-card').title,'사용현황');
console.log('PASS old detail links → startup project, current Goal controls and explicit-source writes retain engine IDs; foreign detail writes carry its source; raw logs; project board/secondary links; project names without operation labels');

// Project filters and detail sources do not change the home engine target.
await move('/tasks?project=B&view=goals');
assert.equal(document.querySelector('#goal-board [data-action="goal-start"]'),null);
assert.equal(document.querySelector('#goal-board [data-action="goal-stop"]'),null);
assert.equal(document.querySelector('#goal-board [data-action="run-until"]'),null);
const engineAction=async action=>{
 if(!$('engine-menu').matches(':popover-open'))$('engine').click();
 const button=$('engine-menu').querySelector('[data-action="'+action+'"]');assert.ok(button,action);
 button.click();await flush();
 const write=writes.at(-1);assert.equal(write.url.pathname,'/engine/'+action.slice(7));assert.equal(write.url.searchParams.has('project'),false);
 assert.deepEqual(JSON.parse(write.options.body),{});
 snapshot.engine.state=action==='engine-start'?'running':'stopped';snapshot.engine.restarting=false;
 engines.B={...snapshot.engine};await push();assert.equal(run('state.enginePending'),null);
};
await engineAction('engine-start');await engineAction('engine-stop');
assert.equal(run('state.snapshot.project.name'),'Alpha');assert.equal(run('state.snapshot.engine.state'),'stopped');
await move('/tasks?project=&view=status');$('engine').click();
assert.equal($('engine-menu').querySelectorAll('[data-action="engine-start"]').length,1);
assert.equal($('engine-menu').querySelectorAll('[data-action="ui-restart"]').length,1);$('engine-menu').hidePopover();
await move('/projects');
assert.ok(document.querySelector('.project-table th[data-col="engine"]'));
await engineAction('engine-start');await engineAction('engine-stop');
assert.equal(document.querySelectorAll('.project-table td[data-col="running"]').length,2);
console.log('PASS engine controls address one home engine from filtered, all-project and project-list screens');
