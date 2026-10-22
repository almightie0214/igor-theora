// Exercise shipped project panels and Goal navigation; CSS/layout is checked by Go.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {document,run,flush,move,goals,projects,requests} from './console_project_route_test.mjs';
import * as F from './console_project_route_test.mjs';
const $=id=>document.getElementById(id);
for(const p of projects) {
 p.name='Panel-name-'+p.id;
 goals.push({project:p.id,id:'empty',seq:9,title:'No Tasks Goal',status:'open',done:0,total:0,summary:'No task yet'});
}
goals.find(g=>g.project==='A'&&g.id==='g').summary='Goal summary shown';goals.find(g=>g.project==='B'&&g.id==='g').summary='';
await run('readPanels({tables:["projects"]})');await move('/projects');
assert.equal(document.querySelector('header .release-chip'),null);
for(const p of projects) {
 document.querySelector(`[data-project="${p.id}"]`).click();await flush();
 const panel=$('page-detail-body');
 assert.equal($('page-detail').hidden,false);
 assert.equal(panel.querySelector('.detail-context'),null);
 assert.equal(panel.querySelectorAll('h2').length,1);
 assert.equal(panel.querySelector('h2').textContent,p.name);
 assert.equal(panel.textContent.split(p.name).length-1,1,'project name occurs only in h2');
 assert.doesNotMatch(panel.textContent,/Goal 설계/);
 const title=panel.querySelector('#project-goal-g [data-goal-open]');
 assert.equal(title.tag,'button');assert.equal(title.dataset.goalOpen,p.id+'/g/t');
 assert.match(title.textContent,/Goal/);assert.equal(title.hasAttribute('disabled'),false);
  assert.equal(panel.querySelector('#project-goal-g small').textContent,p.id==='A'?'Goal summary shown':'g');
  assert.doesNotMatch(panel.querySelector('#project-goal-g').textContent,/착륙|landing|landed/);
  assert.equal(panel.querySelector('#project-goal-g .badge').classList.contains('open'),true);assert.equal(panel.querySelector('#project-goal-g').children[2].textContent,'전체 1 / 완료 0');
 title.focus();assert.equal(document.activeElement,title,'native button remains focusable');
 const empty=panel.querySelector('#project-goal-empty');
 assert.match(empty.textContent,/No Tasks Goal/);assert.equal(empty.querySelector('button'),null);
 title.click();await flush();
 assert.equal(run('state.selected'),p.id+'/g/t');assert.equal(run('state.detailTab'),'goal');
 assert.equal($('detail').hidden,false);assert.equal($('detail-goal').hidden,false);
 assert.ok(requests.some(path=>path.startsWith('/api/goal/g?project='+p.id)));
 assert.ok($('detail-goal').querySelector(`[data-task="${p.id}/g/t"]`),'Goal tab contains the correct source Task');
 $('close-detail').onclick();await move('/projects');
 document.querySelector(`[data-project="${p.id}"]`).click();
 document.querySelector('[data-project-tab="overview"]').click();
 assert.equal(panel.querySelector('.detail-context'),null);
 assert.equal(panel.textContent.split(p.name).length-1,1,'overview also has a single project heading');
  assert.deepEqual(panel.querySelectorAll('.overview-values dd').map(n=>n.textContent),[p.path,p.current?'main':'—',p.path+'/.theora/config/theora.json']);
 document.querySelector('[data-project-tab="goals"]').click();
}
assert.equal(document.querySelector('#sidebar a[href="/ops"]'),null);
assert.equal(run("consolePath('/ops')"),false);
const js=await readFile(new URL('console/console.js',import.meta.url),'utf8');
assert.doesNotMatch(js,/['"]\/?ops['"]|opsSince|ops-since|retroMetrics|\/api\/retro\/metrics/);
const views=await readFile(new URL('console/views.js',import.meta.url),'utf8');
assert.doesNotMatch(views,/export function retroMetrics|ops-since/);
console.log('PASS panel heads: one project h2 on both tabs, no context row; Goal title is a focusable native button and opens the correct source Goal tab; taskless Goal is text; ops navigation/render/API client removed');

{
 const goal=goals[0];goal.issue_wait=true;goal.issue_close_failed="";goal.summary='';
 await move('/projects');document.querySelector('[data-project="'+goal.project+'"]').click();await flush();
 const row=$('project-goal-g');assert.ok(row);assert.match(row.textContent,/issue 없음 — 대기/);goal.issue_close_failed="issue #23을 닫지 못함";await move('/projects');document.querySelector('[data-project="'+goal.project+'"]').click();await flush();assert.match($("project-goal-g").textContent,/issue #23을 닫지 못함/);
 assert.equal(row.querySelector('small').textContent,goal.id);
 goal.summary='Summary shown';await move('/projects');document.querySelector('[data-project="'+goal.project+'"]').click();await flush();
 assert.match($('project-goal-g').textContent,/Summary shown/);
}
console.log('PASS Goal card summary/id fallback, issue wait and failed issue close');
// A project panel opened from the list returns there through its own back, browser back and close.
{
 const back=F.back;
 await move('/projects');
 const listRow=id=>document.querySelector(`[data-project="${id}"]`);
 const opener=listRow('B');
 opener.click();await flush();
 assert.equal($('page-detail').hidden,false);assert.equal(run('state.projectDetail'),'B');
 assert.equal(run("location.pathname"),'/projects','the opened panel left its list address');
 const stage=$('stage');stage.bounds={width:600,height:800,bottom:0};run('sizePanels()');
 assert.equal($('content-wrap').inert,true,'a narrow project panel left its covered list operable');
 document.querySelector('[data-page-back]').click();await flush();
 assert.equal($('page-detail').hidden,true);assert.equal(run('state.projectOpen'),false);
 assert.equal(run("location.pathname"),'/projects');
 assert.equal(document.activeElement,listRow('B'),'the returned list did not take the panel opener back');
 // Browser back from a panel opened again leaves the panel, not the list.
 listRow('B').click();await flush();assert.equal($('page-detail').hidden,false);
 assert.equal($('content-wrap').inert,true);
 await back(-1);await flush();
 assert.equal($('page-detail').hidden,true,'browser back did not leave the project panel');assert.equal(run('state.projectOpen'),false);
 assert.equal(run("location.pathname"),'/projects','browser back left the list');
 assert.equal(document.activeElement,listRow('B'),'browser back lost the panel opener');
 // The close button returns the same list item.
 listRow('A').click();await flush();assert.equal(run('state.projectDetail'),'A');
 document.querySelector('[data-page-close]').click();await flush();
 assert.equal($('page-detail').hidden,true);assert.equal(run("location.pathname"),'/projects');
 assert.equal(document.activeElement,listRow('A'));
 delete stage.bounds;run('sizePanels()');
 assert.equal($('content-wrap').inert,false);
 console.log('PASS project panel: narrow detail covers the list inert, and its back button, browser back and close each return the list with focus on the opener');
}
