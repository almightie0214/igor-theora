import assert from 'node:assert/strict';
import {boot,run,flush,move,$,document,requests,goals,row,context,location,back,check} from './console_dom_fixture.mjs';

// Search and board view are URL-owned; reload and direct entry consume them.
await move('/tasks?project=B&q=Beta&view=status&page=3');
boot(location.href);await flush();check('B',0,1);assert.equal($('search').value,'Beta');assert.equal(run('state.page'),3);
document.querySelector('[data-board-view="goals"]').click();await flush();assert.equal(location.searchParams.get('view'),'goals');assert.equal(run('state.project'),'B');assert.equal($('search').value,'Beta');assert.ok($('goal-board'));
boot(location.href);await flush();assert.equal(run('state.boardView'),'goals');assert.ok($('goal-board'));
await move('/tasks?project=B&view=status');
const beforeScope=requests.length;await move('/tasks?project=A');await move('/tasks?project=B');check('B',0,1);assert.equal(requests.length,beforeScope,'board scope change must use pushed data');
console.log('PASS URL refresh/direct entry restores query/view/page; slow A cannot overwrite B');
await move('/done?project=A&q=keep&view=tasks&page=2');
const foreign=document.querySelectorAll('tr[data-task]').find(n=>n.dataset.task==='B/g/t');foreign.click();await flush();
assert.equal(run('state.selected'),'B/g/t');assert.equal(new URL(location).searchParams.get('project'),'A');assert.equal(new URL(location).searchParams.get('source'),'B');
assert.equal($('task-compose')!==null,true);assert.ok(document.querySelector('#detail [data-action="retry"]'));
assert.match($('detail-heading').textContent,/Beta Task/);assert.match($('detail-heading').textContent,/Beta ·/);assert.doesNotMatch($('detail-heading').textContent,/읽기 전용/);assert.ok(requests.includes('/api/task/g/t?project=B'));assert.ok(requests.some(p=>p.startsWith('/api/log/g/t?project=B&after=')));
await run("detailTab('goal')");await flush();assert.ok(document.querySelector('#detail [data-action="goal-close"]'));assert.equal(document.querySelector('#detail [data-action="run-until"]'),null,'another project Goal offered the startup project run scope');
const goalTask=document.querySelector('#detail-goal button[data-task]');assert.equal(goalTask.dataset.task,'B/g/t');
goalTask.click();await flush();assert.equal(run('state.selected'),'B/g/t');assert.equal($('detail').hidden,false);
foreign.click();await flush();assert.equal(run('state.selected'),'');assert.equal($('detail').hidden,true);assert.equal(foreign.classList.contains('selected'),false);
assert.equal(location.pathname,'/done');assert.equal(location.searchParams.get('page'),'2');assert.equal(location.searchParams.get('q'),'keep');assert.equal(location.searchParams.get('project'),'A');
foreign.click();await flush();assert.equal(run('state.selected'),'B/g/t');assert.equal($('detail').hidden,false);
console.log('PASS done-row re-click closes to the same page/search/project; the same Task button inside the Goal tab only opens');
// History and a fresh controller both retain the separate list and detail sources.
await back(-1);assert.equal($('detail').hidden,true);await back(1);assert.equal(run('state.selected'),'B/g/t');assert.equal(location.searchParams.get('page'),'2');
// Reload the detail URL, then close back to the independent done-list context.
boot(location.href);await flush();assert.equal(run('state.selected'),'B/g/t');assert.equal(run('state.doneView'),'tasks');assert.equal(run('state.project'),'A');assert.equal($('search').value,'keep');
$('close-detail').onclick();assert.equal(location.pathname,'/done');assert.equal(location.searchParams.get('page'),'2');assert.equal(location.searchParams.get('q'),'keep');assert.equal(location.searchParams.get('project'),'A');
await run('view(++state.serial)');assert.equal($('detail').hidden,true);
console.log('PASS done list scope/query/view/page is independent of foreign detail source; direct detail reload/close; foreign Task/Goal actions offered');
