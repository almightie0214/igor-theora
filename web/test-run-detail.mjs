import assert from 'node:assert/strict';
import { RunDetailController } from './run-detail-model.js';
import { RunOverview } from './run-overview.js';
import { ownerProjectionStatus } from './projection-status.js';
import { taskStageProgress, userStage } from './task-graph-model.js';

assert.match(ownerProjectionStatus('Studio', { Status: 'unavailable' }), /연결이 없습니다/);
assert.deepEqual(userStage('development.triage'), { key: 'review', label: '검토' });

const workflow = () => ({ WorkflowRun: 'task-run', Units: [{ ID: 'impl', Key: 'implement' }] });
const bundle = () => ({ Project: 'p', ID: 'g', Graph: { ID: 'gg', Revision: 1 }, Tasks: [{ ID: 't', Workflow: workflow() }] });
const run = revision => ({ Run: `execution-${revision}`, Task: 't', WorkUnit: 'impl', WorkflowRun: 'task-run', Round: 1, Stage: 'implement' });
const projection = revision => ({
  Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: bundle(revision) }, Frontier: { Units: { impl: { Task: 't', State: 'running' } } } }, Runs: Array.from({ length: revision }, (_, index) => run(index + 1)) } },
  Studio: { Status: 'ok', Data: { Runs: [] } },
});
const observation = (constituent, kind, text = '', status = '') => ({
  constituent, invocation: 'invocation', sequence: 1, target: 'item', target_id: 'message', kind, ...(text ? { text } : {}), ...(status ? { status } : {}),
});
const batch = (sequence, observations, target = 'item', targetID = 'message') => ({
  Sequence: String(sequence), RecordedAt: `2026-09-27T08:05:${String(sequence).padStart(2, '0')}Z`, Run: 'agent-1', Dispatch: 'dispatch-1', Target: target, TargetID: targetID,
  Constituents: observations.map(item => item.constituent), Observations: observations.map(item => ({ ...item, target, target_id: targetID })),
});
const page = Batches => ({
  Manifest: { ID: 'agent-1', Execution: 'execution-1', Goal: 'g', Task: 't', WorkUnit: 'impl', Lane: { Agent: 'agent/haru' } }, Executor: 'development.implement', Batches,
  Next: '0', More: false, CoveredThrough: '2',
});

let revision = 1, snapshotCalls = 0, streamCalls = 0, lateEvent, heldSnapshot, heldProjection;
const api = async (route, query) => {
  if (route === '/api/execution/query') return heldProjection || projection(revision);
  assert.equal(route, '/api/run/logs/query');
  snapshotCalls++;
  if (heldSnapshot) return heldSnapshot;
  if (!query.Snapshot) return {
    Scope: `scope-${revision}`, CoveredThrough: '2', Snapshot: { Through: '2', CandidateThrough: '1', Phase: 'journal', Candidate: '0', Dispatch: '0', Target: '0', Sequence: '1' },
    Pages: [page([batch(1, [observation('fragment-1', 'text_append', 'hello ')])])], Replay: { Batches: [], Through: '0', More: false }, Issues: [{ Owner: 'studio', Cause: 'manifest_identity_mismatch' }],
  };
  return {
    Scope: `scope-${revision}`, CoveredThrough: '2', ReadyThrough: '2',
    Pages: [page([batch(2, [observation('fragment-1', 'text_append', 'MUTATED'), observation('fragment-2', 'text_append', 'world')])])],
    Replay: { Batches: [], Through: '2', More: false }, Issues: [{ Owner: 'studio', Cause: 'manifest_identity_mismatch' }],
  };
};
api.openRunLogStream = async (payload, options) => {
  streamCalls++;
  if (heldSnapshot) return { state: 'closed', cursor: `6.${'a'.repeat(43)}` };
  assert.equal(payload.Scope, `scope-${revision}`);
  assert.equal(payload.After, '2');
  lateEvent = options.onEvent;
  options.onEvent({ type: 'batch', data: { Cursor: `3.${'a'.repeat(43)}`, Batch: batch(3, [observation('fragment-2', 'text_append', 'changed'), observation('fragment-3', 'text_append', '!')]) } });
  options.onEvent({ type: 'batch', data: { Cursor: `4.${'a'.repeat(43)}`, Batch: batch(4, [observation('complete-1', 'item_complete')]) } });
  options.onEvent({ type: 'ready', data: { Cursor: `4.${'a'.repeat(43)}`, Through: '4' } });
  return { state: 'closed', cursor: `4.${'a'.repeat(43)}` };
};

let changes = 0;
const model = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, api, () => changes++, workflow());
await model.refresh();
await new Promise(resolve => setTimeout(resolve, 0));
assert.equal(snapshotCalls, 2, 'one resumable snapshot is paged to ready');
assert.equal(streamCalls, 1, 'one authenticated stream follows the snapshot');
assert.equal(model.overview.dispatches.length, 1);
assert.match(model.overview.warning, /Studio Run identity 불일치.*격리/);
const item = model.overview.dispatches[0].items[0];
assert.equal(item.text, 'hello world!', 'duplicate fragment identity is idempotent even when mutated');
assert.equal(item.complete, true);
assert.equal(item.time, '2026-09-27T08:05:01Z', 'the first durable target event supplies its displayed time');
assert.equal(model.overview.cursor, `4.${'a'.repeat(43)}`, 'sealed decimal cursor is retained exactly');
model.overview.applyBatch(batch(2, [observation('late-old', 'text_append', ' stale')]));
assert.equal(item.text, 'hello world!', 'older target update cannot replace live state');
model.overview.applyBatch(batch(5, [observation('submission', 'submission', '', 'completed')], 'item', 'submission'));
const submission = model.overview.dispatches[0].items.find(value => value.id === 'submission');
assert.equal(submission.text, ''); assert.equal(submission.status, 'completed'); assert.equal(submission.complete, true);
// Public snapshots contain status-only submissions after earlier pages of logs.
// Keep this minimal fixture independent of private live Task content.
let submissionPages = 0, submissionStream;
const submissionAPI = async (_route, query) => {
  submissionPages++;
  if (!query.Snapshot) return {Scope:'public-submission',CoveredThrough:'2',Pages:[page([batch(1,[observation('public-fragment','text_append','Public progress')])])],Snapshot:{Phase:'journal'},Replay:{Batches:[]}};
  assert.deepEqual(query.Snapshot,{Phase:'journal'});
  return {Scope:'public-submission',CoveredThrough:'2',ReadyThrough:'2',Pages:[page([batch(2,[observation('public-submission','submission','','completed')],'item','submission')])],Replay:{Batches:[]}};
};
submissionAPI.openRunLogStream=async (_query,options)=>{submissionStream=options;return new Promise(()=>{});};
const publicSubmission = new RunOverview({project:'p',goal:'g',task:'t',api:submissionAPI,changed(){}});
await publicSubmission.load('public-submission');
assert.equal(submissionPages,2);assert.equal(publicSubmission.error,'');assert.ok(submissionStream);
assert.equal(publicSubmission.dispatches[0].items[0].text,'Public progress');
assert.equal(publicSubmission.dispatches[0].items[1].status,'completed');
submissionStream.onEvent({type:'batch',data:{Cursor:`3.${'a'.repeat(43)}`,Batch:batch(3,[observation('stream-submission','submission','','completed')],'item','stream-submission')}});
assert.equal(publicSubmission.dispatches[0].items.at(-1).text,'');
assert.equal(publicSubmission.dispatches[0].items[0].text,'Public progress');
publicSubmission.dispose();
model.overview.applyBatch({ ...batch(5, [observation('broken-fragment', 'text_append', '**unfinished**')]), Dispatch: 'broken-dispatch', TargetID: 'broken-item', Observations: [{ ...observation('broken-fragment', 'text_append', '**unfinished**'), target_id: 'broken-item' }] });
model.overview.applyBatch({ ...batch(6, [{ ...observation('broken-terminal', 'dispatch_update', '', 'interrupted'), target: 'dispatch', target_id: 'broken-dispatch' }], 'dispatch', 'broken-dispatch'), Dispatch: 'broken-dispatch' });
const broken = model.overview.dispatches.find(dispatch => dispatch.Dispatch === 'broken-dispatch').items[0];
assert.equal(broken.text, '**unfinished**');
assert.equal(broken.interrupted, true, 'dispatch interruption keeps and marks the committed prefix incomplete');
assert.equal(broken.complete, undefined, 'interrupted prefix never becomes final Markdown');

const sameBodyReads = snapshotCalls;
await model.refresh(true);
assert.equal(snapshotCalls, sameBodyReads, 'metadata refresh does not poll log bodies');
let releaseProjection;
heldProjection = new Promise(resolve => { releaseProjection = resolve; });
const changesBeforeBackground = changes;
const backgroundRefresh = model.refresh(true);
await new Promise(resolve => setTimeout(resolve, 0));
assert.equal(changes, changesBeforeBackground, 'background metadata refresh does not flash a foreground loading state');
assert.equal(model.loading, false, 'live log renders do not observe background metadata as foreground loading');
assert.equal(model.backgroundLoading, true, 'background metadata still blocks overlapping refreshes');
releaseProjection(projection(revision));
await backgroundRefresh;
assert.equal(model.backgroundLoading, false);
heldProjection = null;
revision = 2;
await model.refresh(true);
await new Promise(resolve => setTimeout(resolve, 0));
assert.equal(snapshotCalls, sameBodyReads, 'a current Graph revision change does not replace the Task lineage reader');
assert.deepEqual(model.runs.map(value => value.Run), ['execution-1', 'execution-2'], 'execution metadata keeps earlier Task lineage Runs');

const beforeDispose = model.overview.dispatches.length;
let releaseSnapshot;
heldSnapshot = new Promise(resolve => { releaseSnapshot = resolve; });
const replacing = model.overview.load(model.scopeFingerprint, true);
await new Promise(resolve => setTimeout(resolve, 0));
assert.equal(model.overview.dispatches.length, beforeDispose, 'scope replacement keeps verified records while loading');
releaseSnapshot({ Scope: 'scope-replaced', CoveredThrough: '6', ReadyThrough: '6', Pages: [page([batch(6, [observation('replacement', 'text_append', 'replacement')])])], Replay: { Batches: [], Through: '6', More: false } });
await replacing; heldSnapshot = null;
assert.equal(model.overview.scope, 'scope-replaced'); assert.equal(model.overview.dispatches.length, 1);
const afterReplacement = model.overview.dispatches.length;
model.dispose();
lateEvent({ type: 'batch', data: { Cursor: `5.${'a'.repeat(43)}`, Batch: batch(5, [observation('late-task-a', 'text_append', 'wrong task')]) } });
assert.equal(model.overview.dispatches.length, afterReplacement, 'deselected Task generation ignores late stream data');

let quietBodyRequests = 0, quietBodyBytes = 0;
const quietResult = { Scope: 'quiet-scope', CoveredThrough: '1', ReadyThrough: '1', Pages: [page([batch(1, [observation('quiet', 'item_complete')])])], Replay: { Batches: [], Through: '1', More: false } };
const quietAPI = async route => {
  if (route === '/api/execution/query') return projection(1);
  assert.equal(route, '/api/run/logs/query'); quietBodyRequests++; quietBodyBytes += Buffer.byteLength(JSON.stringify(quietResult)); return quietResult;
};
quietAPI.openRunLogStream = async () => ({ state: 'closed', cursor: `1.${'a'.repeat(43)}` });
const quiet = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, quietAPI, () => {}, workflow());
await quiet.refresh(); await new Promise(resolve => setTimeout(resolve, 0));
for (let metadataTick = 0; metadataTick < 20; metadataTick++) await quiet.refresh(true);
assert.equal(quietBodyRequests, 1, 'twenty metadata ticks do not repeat the body request');
quiet.dispose();

const originalRequestFrame = globalThis.requestAnimationFrame;
const originalCancelFrame = globalThis.cancelAnimationFrame;
const pendingFrames = new Map();
let nextFrame = 0, resumedEvent, resumedChanges = 0;
globalThis.requestAnimationFrame = callback => { const id = ++nextFrame; pendingFrames.set(id, callback); return id; };
globalThis.cancelAnimationFrame = id => pendingFrames.delete(id);
const resumableAPI = async route => route === '/api/execution/query' ? projection(1) : {
  Scope: 'resume-scope', CoveredThrough: '1', ReadyThrough: '1',
  Pages: [page([batch(1, [observation('resume-prefix', 'text_append', 'hello')])])], Replay: { Batches: [], Through: '1', More: false },
};
resumableAPI.openRunLogStream = async (_, options) => { resumedEvent = options.onEvent; return { state: 'closed', cursor: '1' }; };
const resumable = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, resumableAPI, () => resumedChanges++, workflow());
try {
  await resumable.refresh();
  resumedEvent({ type: 'batch', data: { Cursor: `2.${'a'.repeat(43)}`, Batch: batch(2, [observation('before-suspend', 'text_append', ' pending')]) } });
  assert.equal(pendingFrames.size, 1, 'streamed batch queues a render before suspension');
  resumable.suspend();
  assert.equal(pendingFrames.size, 0, 'suspension cancels the queued render');
  resumable.suspended = false;
  await resumable.refresh();
  const beforeStreamRender = resumedChanges;
  resumedEvent({ type: 'batch', data: { Cursor: `3.${'a'.repeat(43)}`, Batch: batch(3, [observation('after-resume', 'text_append', ' resumed')]) } });
  assert.equal(pendingFrames.size, 1, 'a streamed batch after resume queues a fresh render');
  for (const [id, callback] of pendingFrames) { pendingFrames.delete(id); callback(); }
  assert.equal(resumedChanges, beforeStreamRender + 1, 'the resumed stream notifies the view on the next frame');
  assert.equal(resumable.overview.dispatches[0].items[0].text, 'hello resumed');
} finally {
  resumable.dispose();
  if (originalRequestFrame === undefined) delete globalThis.requestAnimationFrame;
  else globalThis.requestAnimationFrame = originalRequestFrame;
  if (originalCancelFrame === undefined) delete globalThis.cancelAnimationFrame;
  else globalThis.cancelAnimationFrame = originalCancelFrame;
}

const failed = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, async route => {
  if (route === '/api/execution/query') return projection(1);
  throw Error('snapshot unavailable');
}, () => {}, workflow());
await failed.refresh();
assert.equal(failed.overview.loading, false);
assert.equal(failed.overview.retryable, true, 'snapshot failure exposes one retry state');
assert.match(failed.overview.error, /snapshot unavailable/);
failed.dispose();

let scopeCalls = 0;
const scopedAPI = async route => {
  if (route === '/api/execution/query') return projection(1);
  scopeCalls++;
  if (scopeCalls === 1) return { Scope: 'scope-a', CoveredThrough: '1', Snapshot: { Through: '1' }, Pages: [], Replay: { Batches: [], Through: '0', More: false } };
  if (scopeCalls === 2) throw Object.assign(Error('scope changed'), { code: 'run_log_scope_changed' });
  return { Scope: 'scope-b', CoveredThrough: '2', ReadyThrough: '2', Pages: [], Replay: { Batches: [], Through: '2', More: false } };
};
scopedAPI.openRunLogStream = async () => ({ state: 'closed', cursor: '' });
const scoped = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, scopedAPI, () => {}, workflow());
await scoped.refresh();
assert.equal(scopeCalls, 3, 'scope change retries one fresh snapshot');
assert.equal(scoped.overview.scope, 'scope-b'); assert.equal(scoped.overview.error, '');
scoped.dispose();

const activityOwner = { goal: 'g', task: 't', runs: [run(1)], changed() {} };
const semanticCall = (id, category, action, subject, status) => batch(Number(id.slice(1)), [{
  constituent: `${id}-call`, invocation: 'invocation', sequence: 1, target: 'call', target_id: id, kind: 'call', name: 'workspace.read',
  category, action, ...(subject ? { subject } : {}), summary: category === 'investigation' ? '코드 조사' : '도구 사용', ...(status ? { status } : {}),
}], 'call', id);
const receipt = (sequence, id, status) => batch(sequence, [{
  constituent: `${id}-${status}`, invocation: 'invocation', sequence: 2, target: 'call', target_id: id, kind: 'call_receipt', name: 'workspace.read', status,
}], 'call', id);
const dispatchUpdate = (sequence, dispatch, status) => ({ ...batch(sequence, [{
  constituent: `${dispatch}-${status}`, invocation: 'invocation', sequence: 1, target: 'dispatch', target_id: dispatch, kind: 'dispatch_update', status,
}], 'dispatch', dispatch), Dispatch: dispatch });
const activityPage = (agent, Batches, id = 'agent-1') => ({ ...page(Batches), Manifest: { ...page([]).Manifest, ID: id, Lane: { Agent: agent } }, Batches: Batches.map(value => ({ ...value, Run: id })) });
const activitySignature = overview => overview.activities.map(activity => ({
  id: activity.id, worker: activity.worker, kind: activity.kind, firstSequence: String(activity.firstSequence),
  members: activity.members.map(member => member.id), status: activity.status, subjects: activity.subjects,
}));

const activity = new RunOverview(activityOwner);
activity.applyPage(activityPage('agent/haru', [
  semanticCall('c1', 'investigation', 'read', 'web/a.js'),
  semanticCall('c2', 'investigation', 'search', '작업공간'),
  semanticCall('c3', 'investigation', 'read', 'web/b.js'),
  semanticCall('c4', 'modification', 'modify', 'web/a.js'),
]), false);
assert.deepEqual(activitySignature(activity).map(({ worker, kind, members }) => ({ worker, kind, members })), [
  { worker: 'agent/haru', kind: 'investigation', members: ['c1', 'c2', 'c3'] },
  { worker: 'agent/haru', kind: 'modification', members: ['c4'] },
], 'same-worker investigation calls bundle from the first call and modification closes it');
const firstActivityID = activity.activities[0].id;
activity.applyBatch(receipt(5, 'c1', 'completed'), false);
activity.applyBatch(receipt(6, 'c2', 'failed'), false);
assert.equal(activity.activities[0].id, firstActivityID, 'late receipts retain the original activity identity and position');
assert.equal(activity.activities[0].status, 'partial_failure');
activity.applyBatch(semanticCall('c7', 'investigation', 'read', 'web/c.js'), false);
assert.deepEqual(activity.activities.map(value => value.members.map(member => member.id)), [['c1', 'c2', 'c3'], ['c4'], ['c7']], 'a late failure fences only later calls');
const beforeDuplicate = activitySignature(activity);
activity.applyBatch(semanticCall('c7', 'investigation', 'read', 'web/c.js'), false);
activity.applyBatch({ ...receipt(5, 'c1', 'effect_unknown'), Sequence: '4' }, false);
assert.deepEqual(activitySignature(activity), beforeDuplicate, 'duplicate and stale target batches are idempotent');

activity.applyPage(activityPage('agent/sora', [semanticCall('c8', 'investigation', 'search', '작업공간')], 'agent-2'), false);
assert.equal(activity.activities.at(-1).worker, 'agent/sora', 'worker identity comes from Manifest.Lane.Agent');

const boundaries = new RunOverview(activityOwner);
boundaries.applyPage(activityPage('agent/haru', [
  semanticCall('c1', 'investigation', 'read', 'web/a.js'),
  batch(2, [observation('message', 'text_append', '확인 중')]),
  semanticCall('c3', 'investigation', 'search', '작업공간'),
  semanticCall('c4', 'check', 'check', 'web/test-run-detail.mjs'),
  semanticCall('c5', 'investigation', 'read', 'web/b.js'),
  semanticCall('c6', 'other', 'run', ''),
  semanticCall('c7', 'investigation', 'read', 'web/c.js'),
]), false);
assert.deepEqual(boundaries.activities.map(value => value.kind), ['investigation', 'message', 'investigation', 'check', 'investigation', 'other', 'investigation'], 'messages, checks and other actions close investigation bundles');
boundaries.applyBatch(receipt(8, 'c7', 'effect_unknown'), false);
assert.equal(boundaries.activities.at(-1).status, 'effect_unknown', 'effect unknown remains distinct from failure');

const providerCalls = [
  dispatchUpdate(1, 'provider-dispatch-1', 'pending'),
  { ...semanticCall('c2', 'investigation', 'read', 'web/a.js'), Dispatch: 'provider-dispatch-1' },
  dispatchUpdate(3, 'provider-dispatch-1', 'recorded'),
  dispatchUpdate(4, 'provider-dispatch-2', 'pending'),
  { ...semanticCall('c5', 'investigation', 'search', '작업공간'), Dispatch: 'provider-dispatch-2' },
  dispatchUpdate(6, 'provider-dispatch-2', 'recorded'),
];
const providerOverview = new RunOverview(activityOwner);
providerOverview.applyPage(activityPage('agent/haru', providerCalls), false);
assert.deepEqual(providerOverview.activities.map(value => value.members.map(member => member.id)), [['c2', 'c5']], 'normal dispatch metadata does not close same-worker investigation bundles across provider invocations');

for (const status of ['failed', 'effect_unknown']) {
  const failureBoundary = new RunOverview(activityOwner);
  failureBoundary.applyPage(activityPage('agent/haru', [semanticCall('c1', 'investigation', 'read', 'web/a.js'), semanticCall('c2', 'investigation', 'read', 'web/b.js')]), false);
  failureBoundary.applyBatch(receipt(3, 'c1', status), false);
  failureBoundary.applyBatch(semanticCall('c4', 'investigation', 'read', 'web/c.js'), false);
  assert.deepEqual(failureBoundary.activities.map(value => value.members.map(member => member.id)), [['c1', 'c2'], ['c4']], `${status} receipt alone fences later investigation calls`);
}

const providerPartition = split => {
  const value = new RunOverview(activityOwner);
  value.applyPage(activityPage('agent/haru', providerCalls.slice(0, split)), false);
  for (const valueBatch of providerCalls.slice(split)) value.applyBatch(valueBatch, false);
  return activitySignature(value);
};
assert.deepEqual(providerPartition(1), providerPartition(providerCalls.length), 'dispatch metadata groups identically across snapshot, replay and live partitions');

const observations = [semanticCall('c1', 'investigation', 'read', 'web/a.js'), semanticCall('c2', 'investigation', 'search', '작업공간'), semanticCall('c3', 'investigation', 'read', 'web/b.js'), semanticCall('c4', 'modification', 'modify', 'web/a.js')];
const partition = split => {
  const value = new RunOverview(activityOwner);
  value.applyPage(activityPage('agent/haru', observations.slice(0, split)), false);
  for (const valueBatch of observations.slice(split)) value.applyBatch(valueBatch, false);
  value.applyBatch(receipt(5, 'c1', 'completed'), false); value.applyBatch(receipt(6, 'c2', 'failed'), false);
  value.applyBatch(semanticCall('c7', 'investigation', 'read', 'web/c.js'), false);
  return activitySignature(value);
};
assert.deepEqual(partition(1), partition(4), 'snapshot, replay and live partitions produce identical stable activities');

const historical = new RunOverview(activityOwner);
historical.applyPage(activityPage('agent/haru', [
  { ...semanticCall('c1', 'other', 'run', ''), Sequence: '0', RecordedAt: '' },
  { ...semanticCall('c2', 'other', 'run', ''), Sequence: '0', RecordedAt: '' },
]), false);
assert.deepEqual(historical.activities.map(value => [value.members[0].id, value.time]), [['c1', ''], ['c2', '']], 'sequence-zero history keeps insertion order and missing time');

let identityValid = false;
const identityOwner = { ...activityOwner, api: async () => ({
  Scope: 'identity-scope', CoveredThrough: '1', ReadyThrough: '1',
  Pages: [identityValid ? activityPage('agent/haru', [semanticCall('c1', 'investigation', 'read', 'web/a.js')]) : { ...activityPage('agent/haru', []), Manifest: { ...page([]).Manifest, Lane: { Agent: 'bad\nagent' } } }],
  Replay: { Batches: [], Through: '1', More: false },
}) };
const identity = new RunOverview(identityOwner);
identity.applyPage(activityPage('agent/verified', [semanticCall('c1', 'investigation', 'read', 'web/a.js')]), false);
const verifiedIdentity = activitySignature(identity);
await identity.load('identity');
assert.deepEqual(activitySignature(identity), verifiedIdentity, 'malformed identity preserves verified activity state');
assert.equal(identity.retryable, true); assert.equal(identity.error, '작업 로그 identity 불일치');
assert.doesNotMatch(identity.error, /bad|executor|development/);
identityValid = true; await identity.load('identity');
assert.equal(identity.activities[0].worker, 'agent/haru', 'a later valid snapshot recovers in place');

const compact = taskStageProgress({ Bundle: bundle(1) }, 't', projection(1).Flow.Data.Runtime);
assert.deepEqual(compact.map(({ stage, state }) => [stage, state]), [
  ['implementation', 'running'], ['verification', 'unknown'], ['review', 'unknown'], ['correction', 'unknown'], ['integration', 'unknown'],
]);
assert.ok(changes > 0);
console.log(`PASS: paged snapshot, stable-target reduction, stream cursor, generation fence; metadata_ticks=20 body_requests=${quietBodyRequests} deserialized_bytes=${quietBodyBytes}`);
