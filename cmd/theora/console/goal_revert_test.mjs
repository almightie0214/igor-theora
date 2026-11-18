
import assert from 'node:assert/strict';
import {boot,run,flush,$,goals,apiOverrides,writes} from './console_dom_fixture.mjs';
const goal=goals.find(g=>g.project==='B');
const [task]=goal.tasks;
const done={...task,status:'done',blocked_reason:'',merged_commit:''};
const closed={...task,status:'blocked',blocked_reason:'closed: fixture',closed:true};
goal.tasks=[done,{...task,id:'other',seq:2,status:'ready',blocked_reason:''}];
boot('http://fixture.invalid/task/g/t?source=B&from=tasks&project=A');await flush();
await run("detailTab('goal')");await flush();
const button=()=>$('goal-data').querySelector('[data-action="goal-revert"]');
const load=async(status,tasks)=>{
 Object.assign(goal,{status,tasks});await run('loadGoal(true)');await flush();
};
assert.equal(button(),null,'open Goal with a done Task');
await load('done',[done]);
assert.ok(button());assert.equal(button().dataset.source,'B');assert.equal(button().dataset.goal,'g');
button().click();await flush();assert.ok($('goal-revert-confirm').open);
$('goal-revert-confirm').querySelector('[data-action="goal-revert-cancel"]').click();await flush();
assert.equal(writes.length,0);assert.equal($('goal-revert-confirm'),null);
button().click();await flush();
apiOverrides.set('/goal/revert?project=B','BE-9\n');
$('goal-revert-confirm').querySelector('[data-action="goal-revert-ok"]').click();await flush();
assert.equal(writes.length,1);assert.equal(writes[0].url.pathname,'/goal/revert');
assert.equal(writes[0].url.search,'?project=B');
assert.equal(writes[0].options.headers['Content-Type'],'application/x-www-form-urlencoded');
assert.equal(String(writes[0].options.body),'goal=g');
assert.match($('toasts').textContent,/BE-9/);

await load('closed',[closed]);
assert.equal(button(),null,'closed Goal without a done Task');
await load('closed',[done,{...closed,id:'other',seq:2}]);
assert.ok(button(),'closed Goal with a done Task but no merge range');
const refusal='되돌릴 변경이 없습니다';
run(`
 const revertFetch=fetch;
 fetch=async(path,options)=>{
  const response=await revertFetch(path,options);
  if(path==='/goal/revert?project=B' && options?.method==='POST'){
   return {ok:false,status:400,text:async()=>${JSON.stringify(refusal+'\n')}};
  }
  return response;
 };
`);
button().click();await flush();assert.ok($('goal-revert-confirm').open);
$('goal-revert-confirm').querySelector('[data-action="goal-revert-ok"]').click();await flush();
assert.equal(writes.length,2);
assert.equal($('goal-revert-confirm'),null);
assert.equal($('toasts').querySelector('[role="alert"] .toast-title')?.textContent.trim(),refusal);
console.log('PASS revert button for done and partially completed closed Goals, cancellation, source, success and refusal toasts');
