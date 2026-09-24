import assert from 'node:assert/strict';
import { ScopeController, scopeSelection, scopeTargetState } from './scope-model.js';

const ref = Task => ({ Goal: 'g', Task });
const preview = (mode = 'until') => ({
  Policy: { Revision: 1 },
  Decision: { Project: 'p', Targets: [ref('D')], Required: [{ Ref: ref('B'), Automatic: true, State: 'active' }, { Ref: ref('D'), State: 'pending' }], Reused: [{ Ref: ref('A') }], Endpoints: [{ Ref: ref('D'), Mode: mode }] },
  Selection: { Mode: 'through_tasks', Endpoints: [ref('D')] }, Graphs: [{ Goal: 'g', Graph: { ID: 'graph', Revision: 3 } }],
  ScopeRevision: 2, CandidateDigest: Array(32).fill(4), Change: { Kind: 'replace', Added: [ref('D')], Removed: [ref('G')] },
  ExistingRuns: [{ Ref: ref('B'), Run: 'run-b', Included: true }, { Ref: ref('G'), Run: 'unknown-g', Included: false, SlotState: 'quarantined' }], Nodes: [],
});
const calls = [];
let failure, pendingPreview;
let nextPreview = preview();
const model = new ScopeController('p', async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route.endsWith('/preview')) return pendingPreview ? await pendingPreview : { ...nextPreview, Selection: body.Selection };
  if (route.endsWith('/approve')) {
    if (failure) throw failure;
    return { Project: 'p', CommandID: body.CommandID, Revision: 3, PreviewDigest: body.PreviewDigest, Selection: body.Selection, Graphs: body.ExpectedGraphs };
  }
  if (route.endsWith('/control/query')) return { Control: { Project: 'p', Revision: 4, Paused: true }, ScopeRevision: 2, ExistingRuns: preview().ExistingRuns };
  if (route.endsWith('/progress')) return { Project: 'p', ScopeRevision: 2, Complete: false, Goals: [] };
  return { Project: 'p', Revision: 2, Members: [ref('B')] };
}, () => {}, () => 'command-1');
assert.deepEqual(scopeSelection({ kind: 'project' }), { Mode: 'project' });
assert.deepEqual(scopeSelection({ kind: 'goal', goal: 'g', task: 'D' }), { Mode: 'through_tasks', Endpoints: [ref('D')] });
assert.deepEqual(scopeSelection({ kind: 'task', goal: 'g', task: 'D' }), { Mode: 'through_tasks', Endpoints: [ref('D')] });
const snapshot = { Goals: [{ Bundle: { ID: 'g', Tasks: ['A', 'B', 'D'].map(ID => ({ ID })), Edges: [{ From: 'A', To: 'B' }, { From: 'B', To: 'D' }] }, Tasks: { A: 'succeeded', B: 'active', D: 'pending' } }] };
assert.equal(scopeTargetState(snapshot, { kind: 'project' }, { freshness: 'current', command: { state: 'idle' } }).kind, 'active');
assert.equal(scopeTargetState(snapshot, { kind: 'goal', goal: 'g' }, { freshness: 'current', command: { state: 'idle' } }).kind, 'active');
assert.equal(scopeTargetState(snapshot, { kind: 'task', goal: 'g', task: 'D' }, { freshness: 'current', command: { state: 'idle' } }).kind, 'active');
const unfinishedPredecessor = { Goals: [{ Bundle: snapshot.Goals[0].Bundle, Tasks: { A: 'succeeded', B: 'pending', D: 'succeeded' } }] };
assert.equal(scopeTargetState(unfinishedPredecessor, { kind: 'goal', goal: 'g', task: 'D' }, { freshness: 'current', command: { state: 'idle' } }).kind, 'start');
assert.equal(scopeTargetState(unfinishedPredecessor, { kind: 'task', goal: 'g', task: 'D' }, { freshness: 'current', command: { state: 'idle' } }).kind, 'start');
assert.equal(scopeTargetState(snapshot, { kind: 'task', goal: 'g', task: 'D' }, { freshness: 'current', command: { state: 'idle' } }, 'stale').kind, 'unknown');
assert.equal(scopeTargetState({ Goals: [{ Bundle: { ID: 'g', Tasks: [{ ID: 'D' }] }, Tasks: { D: 'failed' } }] }, { kind: 'task', goal: 'g', task: 'D' }, { freshness: 'current', command: { state: 'idle' } }).kind, 'blocked');
assert.equal(scopeTargetState({ Goals: [{ Bundle: { ID: 'g', Tasks: [{ ID: 'D' }, { ID: 'E' }] }, Tasks: { D: 'pending' } }] }, { kind: 'goal', goal: 'g' }, { freshness: 'current', command: { state: 'idle' } }).kind, 'unknown');
assert.equal(scopeTargetState(snapshot, { kind: 'task', goal: 'g', task: 'D' }, { freshness: 'stale', command: { state: 'idle' } }).kind, 'unknown');
model.setSelection(preview().Selection);
assert.equal(calls.length, 0, 'selection is local only');
await model.loadPreview();
assert.equal(calls.length, 1, 'preview never approves or claims');
failure = new Error('response lost');
await model.approve();
assert.equal(model.command.state, 'pending');
const original = structuredClone(model.command.payload);
model.setSelection({ Mode: 'project' });
await model.approve();
assert.equal(calls.filter(([r]) => r.endsWith('/approve')).length, 1);
failure = Object.assign(new Error('HTTP 403'), { definitive: true });
await model.retry();
assert.equal(model.command.state, 'pending', 'denied replay cannot disprove prior commit');
failure = null;
await model.retry();
assert.equal(model.command.state, 'accepted');
assert.deepEqual(calls.filter(([r]) => r.endsWith('/approve')).map(([, b]) => b), [original, original, original]);
assert.equal(original.ExpectedScopeRevision, 2);
assert.deepEqual(original.ExpectedGraphs, preview().Graphs);
assert.deepEqual(original.PreviewDigest, preview().CandidateDigest);
assert.equal(model.preview, null, 'accepted receipt is not an active preview');
nextPreview = { ...preview(), Change: { Kind: 'replace', Added: [ref('D')], Removed: [ref('G')] } };
model.unfinished = item => item.Task === 'G';
await model.start(scopeSelection({ kind: 'task', goal: 'g', task: 'D' }), { kind: 'task', goal: 'g', task: 'D' });
assert.deepEqual(model.confirmation.removed, [ref('G')]);
assert.equal(calls.filter(([r]) => r.endsWith('/approve')).length, 3, 'replacement does not approve before confirmation');
model.setSelection(scopeSelection({ kind: 'project' }));
assert.deepEqual(model.selection, scopeSelection({ kind: 'task', goal: 'g', task: 'D' }), 'confirmation freezes the initiating selection');
await model.confirmReplacement();
assert.equal(model.command.state, 'accepted');
assert.deepEqual(calls.filter(([r]) => r.endsWith('/approve')).at(-1)[1].Selection, scopeSelection({ kind: 'task', goal: 'g', task: 'D' }));
await model.loadPreview();
failure = Object.assign(new Error('scope_preview_stale'), { definitive: true });
await model.approve();
assert.equal(model.command.state, 'rejected');
assert.equal(model.preview, null, 'stale preview requires explicit refresh and new approval');
await model.refresh();
assert.equal(model.control.Control.Paused, true);
assert.equal(model.control.ExistingRuns.length, 2, 'drain retains outside/quarantined runs');
model.command = { state: 'rejected', reason: 'HTTP 403', retryable: false };
model.authorizationRenewed();
assert.deepEqual(model.command, { state: 'idle' }, 'renewed credentials clear only a definitive authorization rejection');
model.command = { state: 'pending', reason: 'HTTP 401', retryable: true };
model.authorizationRenewed();
assert.equal(model.command.state, 'pending', 'renewal never clears an uncertain command');
model.command = { state: 'idle' };
let resolve;
pendingPreview = new Promise(done => { resolve = done; });
nextPreview = { ...preview(), Change: { Kind: 'add', Added: [ref('D')], Removed: [] } };
const loading = model.start(scopeSelection({ kind: 'project' }), { kind: 'project' });
await Promise.resolve();
await model.start(scopeSelection({ kind: 'goal', goal: 'g', task: 'D' }), { kind: 'goal', goal: 'g', task: 'D' });
resolve({ ...preview(), Selection: scopeSelection({ kind: 'project' }), Change: { Kind: 'add', Added: [ref('D')], Removed: [] } });
await loading;
assert.deepEqual(model.command.payload.Selection, scopeSelection({ kind: 'project' }), 'late clicks cannot replace the initiating target');
assert.equal(calls.filter(([route]) => route.endsWith('/preview')).at(-1)[1].Selection.Mode, 'project');
assert.ok(calls.every(([route]) => !route.includes('claim') && !route.includes('dispatch')));
// Independent queries cannot claim to be one atomic state when scope revisions differ.
const inconsistent = new ScopeController('p', async route => {
  if (route.endsWith('/control/query')) return { Control: { Project: 'p', Revision: 1, Paused: false }, ScopeRevision: 2 };
  if (route.endsWith('/progress')) return { Project: 'p', ScopeRevision: 3 };
  return { Project: 'p', Revision: 3 };
}, () => {});
await inconsistent.refresh();
assert.equal(inconsistent.freshness, 'error');
assert.equal(inconsistent.control, null);
const malformed = new ScopeController('p', async route => route.endsWith('/preview') ? { ...preview(), CandidateDigest: [1] } : {}, () => {});
await malformed.loadPreview();
assert.equal(malformed.preview, null);
assert.match(malformed.previewStatus, /실패/);
// Go encodes nil Graphs as JSON null for a valid empty Project snapshot.
const emptyPreview = {
  ...preview(),
  Decision: { Project: 'p', Targets: null, Required: null, Reused: null, Endpoints: null },
  Selection: { Mode: 'project', Goals: null, Endpoints: null },
  Graphs: null, ScopeRevision: 0,
  Change: { Kind: 'add', Added: null, Removed: null, Retained: null },
  ExistingRuns: null, Nodes: null, Parallel: null, ClaimCandidates: null,
};
const emptyCalls = [];
let emptyReceipt;
const empty = new ScopeController('p', async (route, body) => {
  emptyCalls.push([route, JSON.parse(JSON.stringify(body))]);
  if (route.endsWith('/preview')) return JSON.parse(JSON.stringify(emptyPreview));
  if (route.endsWith('/approve')) {
    emptyReceipt = { Project: 'p', CommandID: body.CommandID, Revision: 1, Selection: emptyPreview.Selection, Graphs: null, PreviewDigest: emptyPreview.CandidateDigest, Members: null, Change: emptyPreview.Change };
    return emptyReceipt;
  }
  if (route.endsWith('/control/query')) return { Control: { Project: 'p', Revision: 0, Paused: false }, ScopeRevision: 1, ExistingRuns: null };
  if (route.endsWith('/progress')) return { Project: 'p', ScopeRevision: 1, Complete: true, Remaining: null, Goals: null, ExistingRuns: null };
  return emptyReceipt;
}, () => {}, () => 'empty-project-approval');
empty.setSelection({ Mode: 'project' });
await empty.loadPreview();
assert.deepEqual(empty.preview, emptyPreview, 'empty Project preview preserves nullable owner evidence');
assert.equal(emptyCalls.length, 1, 'empty preview does not approve implicitly');
await empty.approve();
assert.equal(empty.command.state, 'accepted');
assert.equal(empty.command.receipt.Graphs, null);
assert.equal(empty.freshness, 'current');
assert.deepEqual(emptyCalls.find(([route]) => route.endsWith('/approve'))[1], {
  Project: 'p', CommandID: 'empty-project-approval', Selection: emptyPreview.Selection,
  ExpectedScopeRevision: 0, ExpectedGraphs: null, PreviewDigest: emptyPreview.CandidateDigest,
});
// Nullable means explicit null or an array, not missing or malformed evidence.
for (const Graphs of [undefined, {}, 'null', 0]) {
  const invalid = new ScopeController('p', async () => ({ ...emptyPreview, Graphs }), () => {});
  await invalid.loadPreview();
  assert.equal(invalid.preview, null);
  assert.match(invalid.previewStatus, /실패/);
}
console.log('scope controller: owner preview, exact retry, stale, pause, race and nullable empty Project checks passed');
