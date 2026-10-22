import assert from 'node:assert/strict';
import {run,flush,move,$,document,body,rows,goals,projects,row,push,writes,engines,snapshot} from './console_dom_fixture.mjs';

await move('/task/g/t?project=B');assert.equal(run('state.selected'),'A/g/t');assert.ok($('task-compose'));assert.match($('detail-heading').textContent,/Alpha Task/);
await run("detailTab('goal')");await flush();assert.equal(document.querySelector('#detail [data-action="run-until"]'),null);
$('task-message').value='current message';
for(const action of ['retry','answer','tell','grant']) {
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
rows[1].status='blocked';rows[1].blocked_reason='budget_exhausted: fixture';await push();
const rowRetry=document.querySelector('#board tr[data-task="B/g/t"] [data-action="retry"]');assert.ok(rowRetry,'the foreign row lost its retry');
rowRetry.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/retry');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');}
await move('/tasks?project=A');await flush();
assert.equal(document.querySelector('#board tr[data-task="A/g/t"] .row-project'),null,'a one-project row repeated its project');
await move('/task/g/t?source=B');const before=writes.length;
assert.equal(document.querySelector('#detail [data-action="run-until"]'),null,'the startup project run scope was offered for another project');
assert.ok(document.querySelector('#detail [data-action="retry"]'));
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
document.querySelector('#detail [data-action="retry"]').click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/retry');assert.equal(write.url.searchParams.get('project'),'B');}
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
assert.match($('quota-card').title,/Alpha/);
console.log('PASS old detail links → startup project, current Goal controls and explicit-source writes retain engine IDs; foreign detail writes carry its source; raw logs; project board/secondary links; project names without operation labels');

// The engine target follows the filter and the clicked project, never the detail's source.
await move('/tasks?project=B&view=goals');
assert.equal(document.querySelector('#goal-board [data-action="goal-start"]'),null);
assert.equal(document.querySelector('#goal-board [data-action="goal-stop"]'),null);
assert.equal(document.querySelector('#goal-board [data-action="run-until"]'),null);
const engineAction=async(action,source,table=false)=>{
 if(!table)$('engine').onclick();
 const root=table?$('content'):$('engine-menu');
 const button=root.querySelector('[data-action="'+action+'"][data-source="'+source+'"]');assert.ok(button,action+' '+source);
 button.click();await flush();
 const write=writes.at(-1);assert.equal(write.url.pathname,'/engine/'+action.slice(7));assert.equal(write.url.searchParams.get('project'),source);
 if(action!=='engine-reload'){
  const engine=source==='A'?snapshot.engine:engines[source];engine.state=action==='engine-start'?'running':'stopped';engine.restarting=false;
  await push();assert.equal(run('state.enginePending'),null);
 }
};
await engineAction('engine-start','B');await engineAction('engine-reload','B');await engineAction('engine-stop','B');
assert.equal(run('state.snapshot.project.name'),'Alpha');assert.equal(run('state.snapshot.engine.state'),'stopped');
await move('/tasks?project=&view=status');$('engine').onclick();
for(const source of ['A','B'])assert.ok($('engine-menu').querySelector('[data-action="engine-start"][data-source="'+source+'"]'));
assert.ok($('engine-menu').textContent.includes('Alpha'));assert.ok($('engine-menu').textContent.includes('Beta'));$('engine-menu').hidePopover();
await move('/projects');
assert.ok(document.querySelector('.project-table th[data-col="engine"]'));
await engineAction('engine-start','B',true);await engineAction('engine-stop','B',true);
assert.equal(document.querySelectorAll('.project-table td[data-col="running"]').length,2);
console.log('PASS engine source: filtered Beta menu start/reload/stop, all-project engine list, project engine column start/stop, startup snapshot unchanged');
