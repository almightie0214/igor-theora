import assert from 'node:assert/strict';
import { RunDetailController } from './run-detail-model.js';
import { loadLogBatch } from './run-log-batch.js';
import { ownerProjectionStatus } from './projection-status.js';
import { taskStageProgress, userStage } from './task-graph-model.js';

assert.match(ownerProjectionStatus('Studio',{Status:'unavailable'}),/연결이 없습니다/);
assert.match(ownerProjectionStatus('Studio',{Status:'not_found',Retryable:false}),/기록이 없습니다.*자동 재시도 대상이 아닙니다/);
assert.match(ownerProjectionStatus('Studio',{Status:'query_failed',Retryable:true,Stale:true}),/실패.*다시 조회.*stale/);

const runs = [
  {Run:'superseded',Task:'t',Node:'old',Graph:'task-graph',Revision:1,Ordinal:1,Stage:'review',Round:1,AttemptReference:'workflow-attempt:old',AttemptState:'historical'},
  {Run:'input',Task:'t',Node:'input',Graph:'task-graph',Revision:2,Ordinal:1,Stage:'input',Round:1,AttemptReference:'workflow-attempt:aaaa',AttemptState:'historical'},
  {Run:'impl',Task:'t',Node:'impl',Graph:'task-graph',Revision:2,Ordinal:1,Stage:'implement',Round:1,AttemptReference:'workflow-attempt:aaaa',AttemptState:'historical'},
  {Run:'review-one',Task:'t',Node:'review-one',Graph:'task-graph',Revision:2,Ordinal:1,Stage:'review',Round:1,AttemptReference:'workflow-attempt:aaaa',AttemptState:'historical'},
  {Run:'review-retry',Task:'t',Node:'review-one',Graph:'task-graph',Revision:2,Ordinal:2,Stage:'review',Round:1,AttemptReference:'workflow-attempt:aaaa',AttemptState:'historical'},
  {Run:'review-two',Task:'t',Node:'review-two',Graph:'task-graph',Revision:2,Ordinal:1,Stage:'review',Round:2,AttemptReference:'workflow-attempt:bbbb',AttemptState:'current'},
  {Run:'fix-two',Task:'t',Node:'fix-two',Graph:'task-graph',Revision:2,Ordinal:1,Stage:'fix',Round:2,AttemptReference:'workflow-attempt:bbbb',AttemptState:'current'},
  {Run:'publish',Task:'t',Node:'publish',Graph:'task-graph',Revision:2,Ordinal:1,Stage:'publish_integration',Round:2,AttemptReference:'workflow-attempt:bbbb',AttemptState:'current'},
];
const bindings = runs.map(run => ({ID:`a-${run.Run}`,NodeRun:run.Run,Goal:'g',Task:'t',Node:run.Node}));
const taskGraph = {Revision:{ID:'task-graph',Revision:2},Nodes:[
  {ID:'input',Key:'input'},{ID:'impl',Key:'implement'},{ID:'review-one',Key:'review'},{ID:'review-two',Key:'review'},{ID:'fix-two',Key:'fix'},{ID:'publish',Key:'publish_integration'},{ID:'opaque',Key:'custom'},
]};
const bundle = {Project:'p',ID:'g',Graph:{ID:'gg',Revision:1},Tasks:[{ID:'t',Graph:taskGraph}]};
const runtime = {Snapshot:{Bundle:bundle},Frontier:{Nodes:{
  input:{Task:'t',State:'succeeded'},impl:{Task:'t',State:'running'},'review-one':{Task:'t',State:'running'},'review-two':{Task:'t',State:'pending'},'fix-two':{Task:'t',State:'parked'},publish:{Task:'t',State:'pending'},opaque:{Task:'t',State:'succeeded'},
}}};
const projection = {Flow:{Status:'ok',Data:{Runtime:runtime,Runs:runs}},Studio:{Status:'ok',Data:{Runs:bindings}}};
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
const model = new RunDetailController('p','g','t',{ID:'gg',Revision:1},api,()=>{},taskGraph);
await model.refresh();
assert.deepEqual(model.runs.map(run=>run.Run),runs.slice(1).map(run=>run.Run),'only the selected Task current execution Graph remains');
assert.equal(model.overview.timeline.Events.length,7,'all current rounds and Node retries remain');
assert.equal(requests.length,2,'one projection and one combined body request');
for (const page of model.overview.pages.values()) page.Events[0].RecordedAt='2026-09-24T00:00:00.000Z';
model.overview.pages.get('a-input').Events[0].Sequence=2;
model.overview.pages.get('a-impl').Events[0].Sequence=1;
assert.deepEqual(model.overview.timeline.Events.filter(event=>['a-input','a-impl'].includes(event.Run)).map(event=>event.Sequence),[1,2],'equal timestamps retain global evidence order');
assert.deepEqual([...new Set(model.overview.timeline.Events.filter(event=>event.Stage==='review').map(event=>event.Round))],[1,2]);
assert.equal(model.overview.timeline.Events.filter(event=>event.Stage==='review'&&event.Round===1).length,2,'Node retry remains in its semantic round');
assert.deepEqual(userStage('development.triage'),{key:'review',label:'검토'});
assert.deepEqual(userStage('future_stage'),{key:'unknown',label:'알 수 없는 단계'});
const compact = taskStageProgress({Bundle:bundle},'t',runtime);
assert.deepEqual(compact.map(({stage,state})=>[stage,state]),[
  ['implementation','running'],['verification','unknown'],['review','running'],['correction','parked'],['integration','pending'],['unknown','unknown'],
]);
model.overview.loadedAt=0;
delay=true;
const disposed=model.overview.moreEvents();
model.dispose(); release(); await disposed;
assert.equal(model.overview.pages.size,7);
delay=false;
const bad=new RunDetailController('p','g','t',{ID:'gg',Revision:2},api,()=>{},taskGraph);
await bad.refresh(); assert.match(bad.error,/revision/); assert.equal(bad.evidenceAvailable,false);
const unavailable=new RunDetailController('p','g','t',{ID:'gg',Revision:1},async()=>({Flow:{Status:'not_found',Retryable:false}}),()=>{},taskGraph);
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
const batchBindings=bindings.slice(1,4);
await loadLogBatch(owner,batchBindings,pages,logs,()=>true,()=>{});
assert.equal(batchCalls,4);
assert.equal(logs.size,3);
owner.api=async()=>({Pages:[{...page({Agent:batchBindings[0].ID,Refresh:[]}),Manifest:{...batchBindings[0],Task:'foreign'}}]});
await assert.rejects(()=>loadLogBatch(owner,[batchBindings[0]],new Map(),new Map(),()=>true,()=>{}),/identity/);
console.log('PASS: current Graph filtering, complete rounds/retries, compact stages, chronology, continuation and identity fences');
