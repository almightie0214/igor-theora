import assert from 'node:assert/strict';
import { ScopeController, endpointLabel, scopeMark } from './scope-model.js';

const ref = Task => ({ Goal: 'g', Task });
const preview = (mode = 'until') => ({
  Decision: { Project: 'p', Targets: [ref('D')], Required: [{ Ref: ref('B'), Automatic: true, State: 'active' }, { Ref: ref('D'), State: 'pending' }], Reused: [{ Ref: ref('A') }], Endpoints: [{ Ref: ref('D'), Mode: mode }] },
  Selection: { Mode: 'through_tasks', Endpoints: [ref('D')] }, Graphs: [{ Goal: 'g', Graph: { ID: 'graph', Revision: 3 } }],
  ScopeRevision: 2, CandidateDigest: Array(32).fill(4), Change: { Kind: 'replace', Added: [ref('D')], Removed: [ref('G')] },
  ExistingRuns: [{ Ref: ref('B'), Run: 'run-b', Included: true }, { Ref: ref('G'), Run: 'unknown-g', Included: false, SlotState: 'quarantined' }], Nodes: [],
});
const calls = [];
let failure, pendingPreview;
const model = new ScopeController('p', async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route.endsWith('/preview')) return pendingPreview ? await pendingPreview : preview();
  if (route.endsWith('/approve')) {
    if (failure) throw failure;
    return { Project: 'p', CommandID: body.CommandID, Revision: 3, PreviewDigest: body.PreviewDigest, Selection: body.Selection, Graphs: body.ExpectedGraphs };
  }
  if (route.endsWith('/control')) {
    if (failure) throw failure;
    return { Project: 'p', CommandID: body.CommandID, Revision: 5, ScopeRevision: 2, Paused: body.Paused };
  }
  if (route.endsWith('/control/query')) return { Control: { Project: 'p', Revision: 4, Paused: true }, ScopeRevision: 2, ExistingRuns: preview().ExistingRuns };
  if (route.endsWith('/progress')) return { Project: 'p', ScopeRevision: 2, Complete: false, Goals: [] };
  return { Project: 'p', Revision: 2, Members: [ref('B')] };
}, () => {}, () => 'command-1');
model.setSelection(preview().Selection);
assert.equal(calls.length, 0, 'selection is local only');
await model.loadPreview();
assert.equal(calls.length, 1, 'preview never approves or claims');
assert.equal(endpointLabel(preview().Decision.Endpoints[0]), 'g / D까지 실행');
assert.equal(endpointLabel(preview('only').Decision.Endpoints[0]), 'g / D만 실행');
assert.equal(endpointLabel(preview('already_complete').Decision.Endpoints[0]), 'g / D · 이미 완료');
assert.equal(scopeMark(preview(), ref('B')), '자동 선행');
assert.equal(scopeMark(preview(), ref('A')), '✓ 완료 재사용');
assert.equal(scopeMark(preview(), ref('G')), '범위 밖');
assert.equal(scopeMark(preview(), ref('D')), '종료점');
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
await model.loadPreview();
failure = Object.assign(new Error('scope_preview_stale'), { definitive: true });
await model.approve();
assert.equal(model.command.state, 'rejected');
assert.equal(model.preview, null, 'stale preview requires explicit refresh and new approval');
await model.refresh();
assert.equal(model.control.Control.Paused, true);
failure = Object.assign(new Error('execution_resume_blocked'), { definitive: true });
await model.setPaused(false, 'operator resume');
assert.equal(model.command.state, 'rejected');
assert.equal(model.control.Control.Paused, true, 'no optimistic resume');
assert.deepEqual(model.command.payload, { Project: 'p', CommandID: 'command-1', ExpectedRevision: 4, ExpectedScopeRevision: 2, Paused: false, Reason: 'operator resume' });
failure = null;
await model.refresh();
await model.setPaused(true, 'drain');
assert.equal(model.command.state, 'accepted');
assert.equal(model.control.ExistingRuns.length, 2, 'drain retains outside/quarantined runs');
let resolve;
pendingPreview = new Promise(done => { resolve = done; });
const loading = model.loadPreview();
model.setSelection({ Mode: 'goals', Goals: ['g'] });
resolve(preview());
await loading;
assert.equal(model.preview, null, 'late preview cannot approve a changed draft');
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
