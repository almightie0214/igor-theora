import assert from 'node:assert/strict';
import { RunDetailController, workflowAttemptLabel } from './run-detail-model.js';
import { loadLogBatch } from './run-log-batch.js';
import { ownerProjectionStatus } from './projection-status.js';

assert.match(ownerProjectionStatus('Studio',{Status:'unavailable'}),/연결이 없습니다/);
assert.match(ownerProjectionStatus('Studio',{Status:'not_found',Retryable:false}),/기록이 없습니다.*자동 재시도 대상이 아닙니다/);
assert.match(ownerProjectionStatus('Studio',{Status:'query_failed',Retryable:true,Stale:true}),/실패.*다시 조회.*stale/);

const runs = [
  {Run:'input',Task:'t',Node:'input',Ordinal:1,Stage:'prepare_integration',Round:1,AttemptReference:'workflow-attempt:aaaa',AttemptState:'historical'},
  {Run:'impl',Task:'t',Node:'impl',Ordinal:1,Stage:'review',Round:1,AttemptReference:'workflow-attempt:aaaa',AttemptState:'historical'},
  {Run:'retry',Task:'t',Node:'impl',Ordinal:1,Stage:'prepare_integration',Round:1,AttemptReference:'workflow-attempt:bbbb',AttemptState:'current'},
];
assert.match(workflowAttemptLabel(runs[0]), /이전 계보/);
assert.match(workflowAttemptLabel(runs[2]), /현행 계보/);
assert.doesNotMatch(workflowAttemptLabel(runs[2]), /현재/);
const bindings = runs.map(run => ({ID:`a-${run.Run}`,NodeRun:run.Run,Goal:'g',Task:'t',Node:run.Node}));
const projection = {Flow:{Status:'ok',Data:{Runtime:{Snapshot:{Bundle:{Project:'p',ID:'g',Graph:{ID:'gg',Revision:1}}}},Runs:runs}},Studio:{Status:'ok',Data:{Runs:bindings}}};
let requests = [], release, delay = false;
function page(source) {
  return {Manifest:bindings.find(binding=>binding.ID===source.Agent),Executor:'구현',Next:1,More:false,Refreshed:source.Refresh.length,
    Events:source.After ? [] : [{Run:source.Agent,Sequence:1,Reference:'dispatch/d/response'}],
    Logs:[{Run:source.Agent,Dispatch:'d',Response:true,Result:{content:[{text:source.Run}]}}]};
}
const api = async (route, q) => {
  requests.push([route,q]);
  if(route==='/api/execution/query') return projection;
  assert.equal(route,'/api/run/logs/query');
  if(delay) await new Promise(resolve=>release=resolve);
  return {Pages:q.Sources.map(page)};
};
const model = new RunDetailController('p','g','t',{ID:'gg',Revision:1},api);
await model.refresh();
assert.equal(model.selected,'@all');
assert.deepEqual(model.attempts.map(attempt => attempt.Key),['attempt:workflow-attempt:aaaa','attempt:workflow-attempt:bbbb']);
assert.equal(model.overview.agent.Events.length,3);
assert.equal(requests.length,2,'one projection and one combined body request');
model.overview.pages.get('a-input').Events[0].RecordedAt='2026-09-24T00:00:00.000Z';
model.overview.pages.get('a-input').Events[0].Sequence=2;
model.overview.pages.get('a-impl').Events[0].RecordedAt='2026-09-24T00:00:00.000Z';
model.overview.pages.get('a-impl').Events[0].Sequence=1;
model.overview.pages.get('a-retry').Events[0].RecordedAt='2026-09-24T00:00:00.000Z';
model.overview.pages.get('a-retry').Events[0].Sequence=3;
assert.deepEqual(model.overview.agent.Events.map(event=>event.Sequence),[1,2,3],'equal timestamps retain global evidence order');
model.select('attempt:workflow-attempt:aaaa');
assert.equal(model.overview.agent.Events.length,2,'exact Prepare ancestry groups one workflow attempt');
model.select('attempt:workflow-attempt:bbbb');
assert.equal(model.overview.agent.Events.length,1);
assert.equal(requests.length,2,'filtering does not fetch again');
model.overview.loadedAt=0; delay=true;
const loading=model.overview.moreEvents();
model.select('attempt:workflow-attempt:aaaa'); release(); await loading;
assert.equal(model.selected,'attempt:workflow-attempt:aaaa','filter does not cancel task-wide loading');
model.overview.loadedAt=0;
const disposed=model.overview.moreEvents();
model.dispose(); release(); await disposed;
assert.equal(model.overview.pages.size,3);
delay=false;
const bad=new RunDetailController('p','g','t',{ID:'gg',Revision:2},api);
await bad.refresh(); assert.match(bad.error,/revision/); assert.equal(bad.evidenceAvailable,false);
const unavailable=new RunDetailController('p','g','t',{ID:'gg',Revision:1},async()=>({Flow:{Status:'not_found',Retryable:false}}));
unavailable.runs = structuredClone(runs); unavailable.projection = structuredClone(projection);
await unavailable.refresh(); assert.match(unavailable.error,/Flow 기록이 없습니다.*자동 재시도 대상이 아닙니다/); assert.equal(unavailable.evidenceAvailable,false);

// Byte-sized continuations advance immediately; duplicate dispatch IDs remain per-agent.
let batchCalls=0;
const owner={project:'p',goal:'g',task:'t',api:async(route,q)=>{
  batchCalls++;
  const source=q.Sources[0], out=page(source);
  if(batchCalls===1){out.More=true;out.Next=1;out.Refreshed=0;}
  else {out.More=false;out.Next=2;out.Events=[];}
  return {Pages:[out]};
}};
const pages=new Map(),logs=new Map();
await loadLogBatch(owner,bindings,pages,logs,()=>true,()=>{});
assert.equal(batchCalls,4);
assert.equal(logs.size,3);
owner.api=async()=>({Pages:[{...page({Agent:bindings[0].ID,Refresh:[]}),Manifest:{...bindings[0],Task:'foreign'}}]});
await assert.rejects(()=>loadLogBatch(owner,[bindings[0]],new Map(),new Map(),()=>true,()=>{}),/identity/);
console.log('PASS: all-first batching, exact workflow-attempt filters, continuation, identity and selection fences');
