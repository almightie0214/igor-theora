import assert from 'node:assert/strict';
import {run,flush,move,$,document,body,rows,goals,projects,row,push,writes} from './console_dom_fixture.mjs';

// Default old links still read the startup source, not the external list scope.
await move('/task/g/t?project=B');assert.equal(run('state.selected'),'A/g/t');assert.ok($('task-compose'));assert.match($('detail-heading').textContent,/Alpha Task/);
await run("detailTab('goal')");await flush();assert.ok(document.querySelector('#detail [data-action="run-until"]'));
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
// A Goal action without a source changes the console's own project.
await run("sendAction('goal-start',{dataset:{goal:'g'}})");assert.equal(writes.at(-1).url.searchParams.has('project'),false);
// A foreign board row keeps its own source. Its row is in the state where the
// startup project's stopped run scope draws a run-until button on its own rows, so a
// foreign row that received that control would show one here; its retry still sends
// to its own project.
await move('/tasks?project=&view=status');await flush();
rows[1].status='ready';rows[1].blocked_reason='';await push();
const foreignRow=document.querySelector('#board tr[data-task="B/g/t"]');
assert.ok(foreignRow,'the foreign board row is missing');
assert.ok(document.querySelector('#board tr[data-task="A/g/t"] [data-action="run-until"]'),'the startup project row lost its own run scope');
assert.equal(foreignRow.querySelector('[data-action="run-until"]'),null,'the startup project run scope was offered on another project row');
assert.equal(foreignRow.getAttribute('aria-label').includes('Beta'),true,'a whole-project row did not name its project');
rows[1].status='blocked';rows[1].blocked_reason='budget_exhausted: fixture';await push();
const rowRetry=document.querySelector('#board tr[data-task="B/g/t"] [data-action="retry"]');assert.ok(rowRetry,'the foreign row lost its retry');
rowRetry.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/retry');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');}
// A single-project board does not repeat its project on each row.
await move('/tasks?project=A');await flush();
assert.equal(document.querySelector('#board tr[data-task="A/g/t"] .row-project'),null,'a one-project row repeated its project');
// A foreign detail's own visible actions carry that row's source.
await move('/task/g/t?source=B');const before=writes.length;
assert.equal(document.querySelector('#detail [data-action="run-until"]'),null,'the startup project run scope was offered for another project');
assert.ok(document.querySelector('#detail [data-action="retry"]'));
// The budget-exhausted detail shows the budget approval action, and it goes to that row's project.
$('task-message').value='';rows[1].status='running';rows[1].stage='implement';rows[1].blocked_reason='';await push();
const tell=$('task-compose').querySelector('[data-action="tell"]');assert.equal(tell.hidden,false,'the running foreign detail hid its instruction action');
$('task-message').value='please instruct';tell.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/tell');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');assert.equal(new URLSearchParams(write.options.body).get('text'),'please instruct');}
// A needs-input block offers the answer action for the same source.
rows[1].status='blocked';rows[1].stage='';rows[1].blocked_reason='needs_input: fixture';await push();
const answer=$('task-compose').querySelector('[data-action="answer"]');assert.equal(answer.hidden,false,'the needs-input foreign detail hid its answer action');
$('task-message').value='the answer';answer.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/answer');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('text'),'the answer');}
// A budget block offers the approval action with the typed reason.
rows[1].blocked_reason='budget_exhausted: fixture';await push();
const grant=$('task-compose').querySelector('[data-action="grant"]');assert.equal(grant.hidden,false,'the budget-blocked foreign detail hid its approval action');
$('task-message').value='need budget';grant.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/grant');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('reason'),'need budget');}
// The retry button in the same detail also names its own source.
$('task-message').value='';
document.querySelector('#detail [data-action="retry"]').click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/retry');assert.equal(write.url.searchParams.get('project'),'B');}
await run("detailTab('goal')");await flush();
$('close-reason').value='done here';
document.querySelector('#detail [data-action="goal-close"]').click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/goal/close');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('reason'),'done here');}
assert.equal(writes.length,before+5);
// Global engine controls belong to Alpha, not the open detail, when they name no source.
await run("sendAction('run-start',{dataset:{}})");assert.equal(writes.at(-1).url.searchParams.has('project'),false);
$('raw').onclick();await flush();assert.equal($('detail-log').textContent,'raw B');
await move('/projects');assert.equal(document.querySelectorAll('.project-table a').length,2);assert.equal(document.querySelectorAll('[data-project]').length,2);
assert.doesNotMatch($('content').textContent,/운영 대상|읽기 전용/);
await run("post('/settings/cache',{claude_ttl:'1h'})");assert.equal(writes.at(-1).url.pathname,'/settings/cache');assert.equal(writes.at(-1).url.searchParams.has('project'),false);
assert.ok(document.querySelector('.project-table a').href.includes('/tasks?project=A'));
document.querySelectorAll('[data-project]')[0].click();document.querySelector('[data-project-tab="overview"]').click();assert.match($('page-detail-body').textContent,/main/);document.querySelector('[data-project-tab="goals"]').click();
document.querySelectorAll('[data-project]')[1].click();assert.match($('page-detail-body').textContent,/Beta/);
const designLink=document.querySelector('[data-goal-open]');assert.equal(designLink.dataset.goalOpen,'B/g/t');designLink.click();await flush();
assert.equal(run('state.selected'),'B/g/t');assert.equal(run('state.detailTab'),'goal');assert.ok(document.querySelector('#detail [data-action="goal-close"]'));
assert.match($('engine-actions').getAttribute('aria-label'),/Alpha/);assert.match($('run-mode').textContent,/Alpha/);assert.match($('quota-card').title,/Alpha/);
console.log('PASS old detail links → startup project, current Goal controls and explicit-source writes retain engine IDs; foreign detail writes carry its source; raw logs; project board/secondary links; project names without operation labels');
