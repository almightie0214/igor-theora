import assert from 'node:assert/strict';
import {boot,flush,move,$,document,requests,rows,goals,projects,apiOverrides,push,run,storage} from './console_dom_fixture.mjs';
const template={...rows[0]},head={...goals[0]};
for(const p of projects)for(const [id,status,total,done] of [['ended','done',1,1],['closed','closed',2,1]]) {
 const tasks=Array.from({length:total},(_,i)=>({...template,project:p.id,goal:id,goal_seq:id==='ended'?3:4,goal_title:p.name+' '+id,id:'child'+i,seq:i+1,title:p.name+' child '+i,status:i<done?'done':'blocked',blocked_reason:i<done?'':'closed: fixture',brief:null}));
 rows.push(...tasks);goals.push({...head,project:p.id,id,seq:id==='ended'?3:4,title:p.name+' '+id,status,closed:status==='closed',summary:p.name+' finished reason',total,done,first_task:'child0',tasks});
}
const one=selector=>document.querySelector(selector), group=id=>one('[data-goal-group="'+id+'"]');
const press=async selector=>{const node=one(selector);assert.ok(node,selector);node.click();await flush();};
const heads=()=>requests.filter(path=>path.startsWith('/api/project-board'));
const path='/api/project-board?project=A&finished=1',summaryPath=path+'&summary=1';
const payload=(summary=false)=>({goals:goals.filter(g=>g.project==='A' && ['done','closed'].includes(g.status)).map(({tasks,...g})=>{if(!summary)delete g.summary;return g;})});
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve};};
const menu=()=>press('[data-column-filter="status"]');
const status=async key=>{if(!one('.column-menu'))await menu();await press('[data-column-value="'+key+'"]');};
const clear=async()=>{if(!one('.column-menu'))await menu();await press('[data-column-clear]');};
storage.delete('boardProjectGroups');storage.delete('boardProjectFolds');
boot('http://fixture.invalid/tasks?project=A&view=goals');await flush();
assert.equal(heads().length,0,'boot must not request finished headers');
assert.match(group('@finished').textContent,/2/);
assert.equal(group('A/ended'),null);
await status('paused');assert.equal(group('@finished'),null);assert.equal(heads().length,0);
await clear();
assert.equal(one('[data-column-value="done"] small').textContent,'2','menu uses finished Tasks, not loaded headers');
assert.equal(one('[data-column-value="blocked"] small').textContent,'1');
const initial=deferred();apiOverrides.set(path,initial.promise);
await status('done');assert.equal(heads().length,1);assert.match(group('@finished').textContent,/—/);
initial.resolve(payload());await flush();assert.match(group('@finished').textContent,/2/);
await press('[data-goal-group="@finished"]');assert.ok(group('A/ended'));assert.ok(group('A/closed'));
const childReads=()=>requests.filter(p=>p.startsWith('/api/goal-tasks/'));
await press('[data-goal-group="A/ended"]');assert.equal(childReads().length,1);assert.ok(one('[data-task="A/ended/child0"]'));
await press('[data-goal-group="@finished"]');await press('[data-goal-group="@finished"]');
assert.equal(heads().length,1,'reopening reuses the same rev');
await push();rows[0].title+=' changed';await push();assert.equal(heads().length,1,'open Task rows do not invalidate finished headers');
apiOverrides.delete(path);
const ended=goals.find(g=>g.project==='A' && g.id==='ended');ended.summary+=' revised';await push();
assert.equal(heads().length,2,'changed finished content requests headers once');
await clear();await status('blocked');assert.ok(group('A/closed'));assert.equal(group('A/ended'),null);
await clear();await press('[data-column-filter="status"]');
console.log('PASS finished headers: boot counts, paused exclusion, pre-read menu counts, deferred filter count, expansion, Task lazy read, same-rev reuse and changed-rev reload');

// Keep usable board headers during a summary upgrade, and share the result back to the board.
const summary=deferred();apiOverrides.set(summaryPath,summary.promise);
await move('/projects');
await press('[data-project="A"]');
assert.equal(heads().at(-1),summaryPath);assert.match($('page-detail-body').textContent,/불러오는 중/);
assert.match($('page-detail-heading').textContent,/전체 4 \/ 완료 2/,'progress includes finished Tasks before summary load');
await move('/tasks?project=A&view=goals');
assert.ok(group('A/ended'),'summary upgrade discarded usable board headers');
assert.doesNotMatch($('goal-board').textContent,/불러오는 중/);
await move('/projects');await press('[data-project="A"]');
summary.resolve(payload(true));await flush();apiOverrides.delete(summaryPath);
const upgraded=heads().length;
await move('/projects');await press('[data-project="A"]');
assert.match($('page-detail-body').textContent,/Alpha finished reason/);assert.equal(heads().length,upgraded,JSON.stringify(heads()));
assert.match($('page-summary').textContent,/Goal 6/);
goals.push({...head,project:'B',id:'extra',status:'done',first_task:'',total:0,done:0,tasks:[]});await push();
assert.match($('page-summary').textContent,/Goal 7/,'a later source base/rows refreshes the aggregate summary');
goals.pop();await push();assert.match($('page-summary').textContent,/Goal 6/);
await press('[data-goal-open="A/ended/child0"]');
assert.equal(run('state.selected'),'A/ended/child0');
console.log('PASS project summary upgrade preserves board headers, panel summary/first_task and aggregate Goal counts');

// A detail with no brief must render its own Goal summary, even on a cold cache.
boot('http://fixture.invalid/task/ended/child0?project=A&view=goals');await flush();
await press('[data-detail-tab="task"]');
assert.match($('detail-overview').textContent,/Alpha finished reason revised/);
assert.equal(heads().length,upgraded,'cold detail must not fetch finished headers');

// Failed board and panel reads are retried by explicit user action, never by repaint.
boot('http://fixture.invalid/tasks?project=A&view=goals');await flush();
apiOverrides.set(path,{then:(_resolve,reject)=>reject(new Error('headers offline'))});
await press('[data-goal-group="@finished"]');
assert.match($('goal-board').textContent,/불러오지 못함 — 다시 펼치세요/);
const failed=heads().length;await push();assert.equal(heads().length,failed);
apiOverrides.delete(path);await press('[data-goal-group="@finished"]');await press('[data-goal-group="@finished"]');
assert.equal(heads().length,failed+1);assert.ok(group('A/ended'));
apiOverrides.set(summaryPath,{then:(_resolve,reject)=>reject(new Error('summary offline'))});await move('/projects');
await press('[data-project="A"]');
assert.match($('page-detail-body').textContent,/불러오지 못함/);assert.match(document.body.textContent,/summary offline/);
const panelFailed=heads().length;await push();assert.equal(heads().length,panelFailed);
apiOverrides.delete(summaryPath);await press('[data-project-tab="overview"]');await press('[data-project-tab="goals"]');
assert.equal(heads().length,panelFailed+1);assert.match($('page-detail-body').textContent,/Alpha finished reason revised/);
console.log('PASS explicit band and Goal-tab retries recover once without repaint loops; cold detail why is independent of headers');

// Two revisions can be in flight; an older response must never replace the new heads.
boot('http://fixture.invalid/tasks?project=A&view=goals');await flush();
const old=deferred();apiOverrides.set(path,old.promise);
const stale=payload();await press('[data-goal-group="@finished"]');
ended.title='Latest finished title';
const latest=deferred();apiOverrides.set(path,latest.promise);await push();
latest.resolve(payload());await flush();assert.match($('goal-board').textContent,/Latest finished title/);
const latestCount=heads().length;old.resolve(stale);await flush();
assert.match($('goal-board').textContent,/Latest finished title/);assert.equal(heads().length,latestCount);
apiOverrides.delete(path);
console.log('PASS stale finished response cannot overwrite a newer base rev');

boot('http://fixture.invalid/tasks?project=A&view=goals');await flush();
apiOverrides.set(path,{then:(_resolve,reject)=>reject(new Error('board projection offline'))});
await press('[data-goal-group="@finished"]');const boardFailed=heads().length;
await move('/projects');await press('[data-project="A"]');
assert.equal(heads().length,boardFailed+1,'board projection failure must not block a summary request');
assert.equal(heads().at(-1),summaryPath);assert.match($('page-detail-body').textContent,/Latest finished title/);
apiOverrides.delete(path);const shared=heads().length;
await move('/tasks?project=A&view=goals');assert.ok(group('A/ended'));assert.equal(heads().length,shared,'panel summary headers serve the board');
console.log('PASS a failed board projection does not block panel reading, and successful panel heads serve the expanded board');
