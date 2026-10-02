import assert from 'node:assert/strict';
import { TaskInputController } from './task-input-model.js';
import { TaskRequirementsController } from './task-requirements.js';
import { ScopeController } from './scope-model.js';
import { RunOverview } from './run-overview.js';
import { createAPI } from './tasks-model.js';

const target = { Project: 'p', Goal: 'g', Task: 't' };
const receipts = command => ({ ...command, Sequence: 1, State: 'waiting', TimelineSequence: '10' });
for (const status of [401, 403, 500]) {
  let fail = true, ids = 0; const sent = [];
  const api = createAPI('authorized', async (_route, options) => {
    assert.equal(options.headers.Authorization, 'Bearer authorized');
    const command = JSON.parse(options.body); sent.push(command);
    return fail ? new Response('', { status }) : Response.json(receipts(command));
  });
  const model = new TaskInputController(target, api, undefined, undefined, () => `input-${++ids}`);
  model.body = '원문'; await model.submit(1);
  assert.equal(model.status, status === 500 ? 'pending' : 'rejected');
  fail = false; await model.submit(1);
  assert.equal(model.status, 'accepted');
  if (status === 500) assert.deepEqual(sent[0], sent[1]);
  const included = { ...model.receipt, State: 'invocation_received', Run: 'run', Invocation: 'call' };
  model.merge([included]); model.merge([receipts(model.command)]);
  assert.equal(model.receipt.Invocation, 'call');
  model.merge([]); assert.equal(model.receipt.State, 'invocation_received');
}
const owner = { Target: { ...target, Kind: 'task' }, Action: 'continue', Reason: 'continuation_ready', HoldGeneration: 2, Graphs: [{ Goal: 'g', Graph: { ID: 'graph', Revision: 1 } }], Intent: { State: 'stopped', Generation: 2 } };
const projection = { Project: 'p', ScopeRevision: 3, Pause: { Project: 'p' }, Targets: [owner] };
let stopped = false, startLost = false, starts = [];
const controlAPI = async (route, request) => {
  if (route.endsWith('/query')) return structuredClone(stopped ? { ...projection, Targets: [{ ...owner, HoldGeneration: 3, Intent: { State: 'stopped', Generation: 3 } }] } : projection);
  if (route.endsWith('/preview')) return { Target: owner.Target, Mode: 'exact', Digest: Array(32).fill(1), HoldGeneration: stopped ? 3 : 2, ScopeRevision: 3, Graphs: owner.Graphs };
  starts.push(request); if (startLost) throw Error('response lost');
  return { CommandID: request.CommandID, Target: owner.Target, Mode: 'exact' };
};
const scope = new ScopeController('p', controlAPI, () => {});
await scope.refresh();
const input = new TaskInputController(target, async (_route, command) => { stopped = true; return receipts(command); }, undefined, scope, () => 'id');
input.body = 'stop 경쟁'; await input.submit(1, true);
assert.equal(input.status, 'accepted'); assert.equal(starts.length, 0); assert.match(input.error, /저장됨, 재개되지 않음/);
stopped = false; await scope.refresh(); startLost = true;
const retry = new TaskInputController(target, async (_route, command) => receipts(command), undefined, scope, () => 'stable-id');
retry.body = 'continue'; await retry.submit(1, true);
assert.equal(scope.command.state, 'pending'); assert.ok(retry.continuation);
startLost = false; await retry.submit(1, true);
assert.equal(retry.continuation, null); assert.deepEqual(starts[0], starts[1]);

let adopted = false, approveCalls = 0;
const preview = { ...target, Effective: 'before', Proposed: 'after', RequirementsRevision: 1, Graph: { ID: 'graph', Revision: 1 } };
const requirements = new TaskRequirementsController(target, async (route, q) => {
  if (route.endsWith('/preview')) return preview;
  if (route.endsWith('/query')) return { ...target, Original: 'before', Effective: adopted ? 'after' : 'before', RequirementsRevision: adopted ? 2 : 1, Amendments: [] };
  if (route.endsWith('/approve')) { approveCalls++; return { CommandID: q.CommandID, Preview: q.Preview, State: adopted ? 'adopted' : 'approved_pending' }; }
  if (!adopted) { adopted = true; throw Error('adopted response lost'); }
  return { CommandID: q.CommandID, Preview: preview, State: 'adopted' };
}, undefined, () => 'amendment');
requirements.proposed = 'after'; await requirements.preview(); await requirements.approve();
assert.equal(requirements.pending, true); assert.equal(requirements.value.Effective, 'after');
await requirements.approve(); assert.equal(requirements.pending, false); assert.equal(requirements.receipt.State, 'adopted'); assert.equal(approveCalls, 2);
const overview = new RunOverview({ project: 'p', goal: 'g', task: 't', changed() {} });
overview.applyInputs([{ ...receipts({ ...target, Command: 'input', Body: 'safe', RequirementsRevision: '1' }) }]);
overview.applyInputs([{ ...receipts({ ...target, Command: 'input', Body: 'safe', RequirementsRevision: '1' }), State: 'invocation_received' }]);
overview.applyInputs([{ ...receipts({ ...target, Command: 'input', Body: 'safe', RequirementsRevision: '1' }) }]);
assert.equal(overview.activities.length, 1); assert.equal(overview.activities[0].members[0].input.State, 'invocation_received');
assert.throws(() => overview.applyInputs([{ ...receipts({ ...target, Task: 'other', Command: 'wrong', Body: 'safe' }) }]), /identity/);
console.log('PASS: Task input auth/replay, stopped-owner race, same Start replay, adoption/Start separation, timeline receipts');

let selected = false, targetRequests = [];
const targetModel = new TaskInputController(target, async (route, q) => {
  if (route.endsWith('/query')) return { ...target, Entries: [{ ...receipts({ ...target, Command: 'source', Body: 'pending', RequirementsRevision: '1', Target: '' }), SelectedTarget: 'work', SelectedTargetCommand: 'select' }], Candidates: [{ Target: 'work', Name: '검토' }], Next: 1, More: false };
  targetRequests.push(q);
  const receipt = { ...q, MessageSequence: 1 };
  if (!selected) { selected = true; throw Error('selection response lost'); }
  return receipt;
}, undefined, undefined, () => 'select');
targetModel.merge([receipts({ ...target, Command: 'source', Body: 'pending', RequirementsRevision: '1', Target: '' })]);
await targetModel.selectTarget('source', 'work'); assert.ok(targetModel.targetCommand);
await targetModel.selectTarget('source', 'other');
assert.deepEqual(targetRequests[0], targetRequests[1]);
assert.equal(targetModel.entries[0].Target, ''); assert.equal(targetModel.entries[0].SelectedTarget, 'work');
assert.equal(targetModel.targetCommand, null);
console.log('PASS: selected target exact replay preserves original input target and identity');
retry.body = '새 입력에는 지난 재개 결과를 표시하지 않음';
await retry.submit(1);
assert.equal(retry.resumeStatus, '', 'new input does not inherit previous Start success');

const storage = new Map();
globalThis.sessionStorage = { getItem: key => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) };
let releaseOldRead;
const oldView = new TaskInputController(target, () => new Promise(resolve => { releaseOldRead = resolve; }));
oldView.body = 'old draft'; oldView.persist(); const oldRead = oldView.refresh(); oldView.dispose();
const currentView = new TaskInputController(target, async () => { throw Error('lost response'); }, undefined, undefined, () => 'new-command');
currentView.body = 'new draft'; await currentView.submit(1);
releaseOldRead({ ...target, Entries: [], Candidates: [], Next: 0, More: false }); await oldRead;
const restoredView = new TaskInputController(target, async () => {});
assert.equal(restoredView.body, 'new draft'); assert.equal(restoredView.command.Command, 'new-command');
let releaseOldWrite;
const oldWriteView = new TaskInputController({ ...target, Task: 'write' }, (_route, q) => new Promise(resolve => { releaseOldWrite = () => resolve(receipts(q)); }), undefined, undefined, () => 'old-write');
oldWriteView.body = 'old write'; const oldWrite = oldWriteView.submit(1); oldWriteView.dispose();
const newWriteView = new TaskInputController({ ...target, Task: 'write' }, async () => {}); newWriteView.body = 'newer draft'; newWriteView.persist();
releaseOldWrite(); await oldWrite;
const restoredWrite = new TaskInputController({ ...target, Task: 'write' }, async () => {});
assert.equal(restoredWrite.body, 'newer draft'); assert.equal(restoredWrite.command.Command, 'old-write', 'uncertain original write remains replayable after disposed response');
delete globalThis.sessionStorage;
console.log('PASS: disposed reads and writes cannot overwrite remounted drafts or uncertain command journals');
globalThis.sessionStorage = { getItem: key => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value) };
let releaseApproval;
const oldRequirements = new TaskRequirementsController(target, (_route, q) => new Promise(resolve => { releaseApproval = () => resolve({ CommandID: q.CommandID, Preview: q.Preview, State: 'approved_pending' }); }), undefined, () => 'pending-amendment');
oldRequirements.proposed = 'approved text'; oldRequirements.previewValue = preview;
const approving = oldRequirements.approve(); oldRequirements.dispose();
const newRequirements = new TaskRequirementsController(target, async () => {}); newRequirements.proposed = 'remounted requirement draft'; newRequirements.persist();
releaseApproval(); await approving;
const restoredRequirements = new TaskRequirementsController(target, async () => {});
assert.equal(restoredRequirements.proposed, 'remounted requirement draft'); assert.equal(restoredRequirements.command.CommandID, 'pending-amendment');
delete globalThis.sessionStorage;

const correctionRoutes = [], correctionCommands = [];
const correctionScope = new ScopeController('p', async (route, q) => {
  correctionRoutes.push(route);
  if (route.endsWith('/query')) return structuredClone(projection);
  if (route.endsWith('/preview')) return { Target: owner.Target, Mode: 'exact', Digest: Array(32).fill(1), HoldGeneration: 2, ScopeRevision: 3, Graphs: owner.Graphs };
  correctionCommands.push(q);
  return { CommandID: q.CommandID, Target: owner.Target, Mode: 'exact' };
}, () => {});
await correctionScope.refresh();
let correctionID = 0;
const correction = new TaskInputController(target, async (route, q) => {
  correctionRoutes.push(route); correctionCommands.push(q); return receipts(q);
}, undefined, correctionScope, () => `correction-${++correctionID}`);
correction.body = '완료 조건은 그대로입니다. 로그의 경고를 테스트 실패로 해석한 부분만 다시 확인해 주세요.';
await correction.submit(1, true, correctionScope.capture(correction.scopeTarget));
assert.equal(correction.status, 'accepted'); assert.equal(correction.continuation, null);
assert.equal(correctionCommands[0].RequirementsRevision, '1');
assert.equal(correctionCommands[1].Mode, 'exact');
assert.deepEqual([...new Set(correctionRoutes)].sort(), ['/api/execution/control/preview','/api/execution/control/query','/api/execution/control/start','/api/task/messages/submit'].sort());
assert.deepEqual(correctionCommands[1].ExpectedGraphs, owner.Graphs, 'interpretation correction reuses existing graph expectation without amendment');
console.log('PASS: interpretation correction uses ordinary input and exact Start without requirement adoption');

let queryFails = false, releaseSend;
const separated = new TaskInputController(target, async (route, q) => {
  if (route.endsWith('/query')) {
    if (queryFails) throw Error('query offline');
    return { ...target, Entries: [], Candidates: [], Next: 0, More: false };
  }
  return new Promise((_resolve, reject) => { releaseSend = reject; });
}, undefined, undefined, () => 'separate-errors');
separated.body = 'preserve send failure';
const failedSend = separated.submit(1); releaseSend(Error('send offline')); await failedSend;
const sendError = separated.error;
queryFails = true; await separated.refresh();
assert.match(separated.queryError, /query offline/); assert.equal(separated.error, sendError);
queryFails = false; await separated.refresh();
assert.equal(separated.queryError, ''); assert.equal(separated.error, sendError, 'successful unrelated query cannot erase send failure');
const replaying = separated.submit(1);
separated.merge([receipts(separated.command)]);
releaseSend(Error('late transport error')); await replaying;
assert.equal(separated.status, 'accepted'); assert.equal(separated.error, '', 'verified receipt wins over late send error');
let releaseStale;
const staleErrors = new TaskInputController(target, () => new Promise((_resolve, reject) => { releaseStale = reject; }));
const staleQuery = staleErrors.refresh(); staleErrors.dispose(); staleErrors.queryError = 'new generation';
releaseStale(Error('old generation')); await staleQuery;
assert.equal(staleErrors.queryError, 'new generation');
console.log('PASS: input query/send errors recover independently; receipts and generation fences reject stale errors');
