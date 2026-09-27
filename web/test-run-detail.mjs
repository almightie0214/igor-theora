import assert from 'node:assert/strict';
import { RunDetailController } from './run-detail-model.js';
import { ownerProjectionStatus } from './projection-status.js';
import { taskStageProgress, userStage } from './task-graph-model.js';

assert.match(ownerProjectionStatus('Studio', { Status: 'unavailable' }), /연결이 없습니다/);
assert.deepEqual(userStage('development.triage'), { key: 'review', label: '검토' });

const graph = revision => ({ Revision: { ID: 'task-graph', Revision: revision }, Nodes: [{ ID: 'impl', Key: 'implement' }] });
const bundle = revision => ({ Project: 'p', ID: 'g', Graph: { ID: 'gg', Revision: 1 }, Tasks: [{ ID: 't', Graph: graph(revision) }] });
const run = revision => ({ Run: `node-${revision}`, Task: 't', Node: 'impl', Graph: 'task-graph', Revision: revision, Round: 1, Stage: 'implement' });
const projection = revision => ({
  Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: bundle(revision) }, Frontier: { Nodes: { impl: { Task: 't', State: 'running' } } } }, Runs: [run(revision)] } },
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
  Manifest: { ID: 'agent-1', NodeRun: 'node-1', Goal: 'g', Task: 't', Node: 'impl' }, Executor: 'development.implement', Batches,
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
    Pages: [page([batch(1, [observation('fragment-1', 'text_append', 'hello ')])])], Replay: { Batches: [], Through: '0', More: false },
  };
  return {
    Scope: `scope-${revision}`, CoveredThrough: '2', ReadyThrough: '2',
    Pages: [page([batch(2, [observation('fragment-1', 'text_append', 'MUTATED'), observation('fragment-2', 'text_append', 'world')])])],
    Replay: { Batches: [], Through: '2', More: false },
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
const model = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, api, () => changes++, graph(1));
await model.refresh();
await new Promise(resolve => setTimeout(resolve, 0));
assert.equal(snapshotCalls, 2, 'one resumable snapshot is paged to ready');
assert.equal(streamCalls, 1, 'one authenticated stream follows the snapshot');
assert.equal(model.overview.dispatches.length, 1);
const item = model.overview.dispatches[0].items[0];
assert.equal(item.text, 'hello world!', 'duplicate fragment identity is idempotent even when mutated');
assert.equal(item.complete, true);
assert.equal(item.time, '2026-09-27T08:05:01Z', 'the first durable target event supplies its displayed time');
assert.equal(model.overview.cursor, `4.${'a'.repeat(43)}`, 'sealed decimal cursor is retained exactly');
model.overview.applyBatch(batch(2, [observation('late-old', 'text_append', ' stale')]));
assert.equal(item.text, 'hello world!', 'older target update cannot replace live state');
model.overview.applyBatch(batch(5, [observation('submission', 'submission', 'sanitized summary', 'completed')], 'item', 'submission'));
const submission = model.overview.dispatches[0].items.find(value => value.id === 'submission');
assert.equal(submission.text, 'sanitized summary'); assert.equal(submission.status, 'completed'); assert.equal(submission.complete, true);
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
assert.equal(snapshotCalls, sameBodyReads + 2, 'one Graph fingerprint change starts one fresh snapshot');

const beforeDispose = model.overview.dispatches.length;
let releaseSnapshot;
heldSnapshot = new Promise(resolve => { releaseSnapshot = resolve; });
const replacing = model.overview.load(model.scopeFingerprint, true);
await new Promise(resolve => setTimeout(resolve, 0));
assert.equal(model.overview.dispatches.length, beforeDispose, 'scope replacement keeps verified records while loading');
releaseSnapshot({ Scope: 'scope-replaced', CoveredThrough: '6', ReadyThrough: '6', Pages: [page([batch(6, [observation('replacement', 'text_append', 'replacement')])])], Replay: { Batches: [], Through: '6', More: false } });
await replacing; heldSnapshot = null;
assert.equal(model.overview.scope, 'scope-replaced'); assert.equal(model.overview.dispatches.length, 1);
model.dispose();
lateEvent({ type: 'batch', data: { Cursor: `5.${'a'.repeat(43)}`, Batch: batch(5, [observation('late-task-a', 'text_append', 'wrong task')]) } });
assert.equal(model.overview.dispatches.length, beforeDispose, 'deselected Task generation ignores late stream data');

let quietBodyRequests = 0, quietBodyBytes = 0;
const quietResult = { Scope: 'quiet-scope', CoveredThrough: '1', ReadyThrough: '1', Pages: [page([batch(1, [observation('quiet', 'item_complete')])])], Replay: { Batches: [], Through: '1', More: false } };
const quietAPI = async route => {
  if (route === '/api/execution/query') return projection(1);
  assert.equal(route, '/api/run/logs/query'); quietBodyRequests++; quietBodyBytes += Buffer.byteLength(JSON.stringify(quietResult)); return quietResult;
};
quietAPI.openRunLogStream = async () => ({ state: 'closed', cursor: `1.${'a'.repeat(43)}` });
const quiet = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, quietAPI, () => {}, graph(1));
await quiet.refresh(); await new Promise(resolve => setTimeout(resolve, 0));
for (let metadataTick = 0; metadataTick < 20; metadataTick++) await quiet.refresh(true);
assert.equal(quietBodyRequests, 1, 'twenty metadata ticks do not repeat the body request');
quiet.dispose();

const failed = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, async route => {
  if (route === '/api/execution/query') return projection(1);
  throw Error('snapshot unavailable');
}, () => {}, graph(1));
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
const scoped = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, scopedAPI, () => {}, graph(1));
await scoped.refresh();
assert.equal(scopeCalls, 3, 'scope change retries one fresh snapshot');
assert.equal(scoped.overview.scope, 'scope-b'); assert.equal(scoped.overview.error, '');
scoped.dispose();

const compact = taskStageProgress({ Bundle: bundle(1) }, 't', projection(1).Flow.Data.Runtime);
assert.deepEqual(compact.map(({ stage, state }) => [stage, state]), [
  ['implementation', 'running'], ['verification', 'unknown'], ['review', 'unknown'], ['correction', 'unknown'], ['integration', 'unknown'],
]);
assert.ok(changes > 0);
console.log(`PASS: paged snapshot, stable-target reduction, stream cursor, generation fence; metadata_ticks=20 body_requests=${quietBodyRequests} deserialized_bytes=${quietBodyBytes}`);
