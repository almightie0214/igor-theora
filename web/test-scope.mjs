import assert from 'node:assert/strict';
import { ScopeController, executionTarget, scopeTargetState } from './scope-model.js';

const target = executionTarget({ kind: 'task', goal: 'g', task: 'A' });
assert.deepEqual(target, { Kind: 'task', Goal: 'g', Task: 'A' });
assert.deepEqual(executionTarget({ kind: 'goal', goal: 'g' }), { Kind: 'goal', Goal: 'g' });

const projection = {
  Project: 'p', ScopeRevision: 0, Pause: { Project: 'p', Revision: 0, Paused: false },
  Targets: [
    { Target: { Kind: 'project', Project: 'p' }, Action: 'start', Reason: 'scope_required', Intent: { State: 'not_started' }, Local: { State: 'idle' }, Recovery: { State: 'ready' }, Effects: { State: 'unconfirmed' }, Usage: { State: 'unconfirmed' } },
    { Target: { Kind: 'task', Project: 'p', Goal: 'g', Task: 'A' }, Action: 'stop', Through: true, Reason: 'running', Intent: { State: 'started', Generation: 0 }, Local: { State: 'running' }, Recovery: { State: 'running' }, Effects: { State: 'unconfirmed' }, Usage: { State: 'unconfirmed' } },
  ],
};
assert.equal(scopeTargetState(projection, { kind: 'task', goal: 'g', task: 'A' }, { freshness: 'current', command: { state: 'idle' } }).action, 'stop');
assert.equal(scopeTargetState(projection, { kind: 'task', goal: 'g', task: 'A' }, { freshness: 'stale', command: { state: 'idle' } }).action, 'none');
assert.match(scopeTargetState({ ...projection, Targets: [{ Target: { Kind: 'goal', Project: 'p', Goal: 'g' }, Action: 'none', Reason: 'preparing' }] }, { kind: 'goal', goal: 'g' }, { freshness: 'current', command: { state: 'idle' } }).guidance, /준비/);
assert.equal(scopeTargetState({ ...projection, Targets: [{ Target: { Kind: 'goal', Project: 'p', Goal: 'g' }, Action: 'continue', Reason: 'continuation_ready' }] }, { kind: 'goal', goal: 'g' }, { freshness: 'current', command: { state: 'idle' } }).action, 'continue');
assert.equal(scopeTargetState({ ...projection, Targets: [{ Target: { Kind: 'goal', Project: 'p', Goal: 'g' }, Action: 'fresh_start', Reason: 'fresh_start' }] }, { kind: 'goal', goal: 'g' }, { freshness: 'current', command: { state: 'idle' } }).action, 'fresh_start');

const calls = [];
let failure = '';
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route.endsWith('/query')) return projection;
  if (failure === 'lost') throw new Error('response lost');
  if (failure === 'stale') throw Object.assign(new Error('execution_start_stale'), { definitive: true, status: 409 });
  if (route.endsWith('/preview')) return { Target: { ...body, Project: body.Project }, Mode: body.Mode || 'exact', HoldGeneration: 0, ScopeRevision: 0, Graphs: [], Digest: Array(32).fill(1), Disposition: 'accepted', Blockers: [] };
  if (route.endsWith('/start')) return { Kind: 'execution_start', Target: { Kind: body.Kind, Project: body.Project, Goal: body.Goal || '', Task: body.Task || '' }, CommandID: body.CommandID, Mode: body.Mode, HoldGeneration: body.ExpectedHoldGeneration, ScopeRevision: 1, Disposition: 'accepted', Blockers: [] };
  if (route.endsWith('/stop')) return { Target: { Kind: body.Kind, Project: body.Project, Goal: body.Goal || '', Task: body.Task || '' }, CommandID: body.CommandID, Generation: body.ExpectedGeneration + 1, Active: true };
  throw new Error(route);
};
let renders = 0;
const model = new ScopeController('p', api, () => renders++, () => 'command-1');
await model.refresh();
await model.start({ kind: 'project' });
assert.deepEqual(calls.slice(1, 4).map(([route]) => route), ['/api/execution/control/preview', '/api/execution/control/query', '/api/execution/control/start']);
assert.equal(calls[3][1].CommandID, 'command-1');
assert.deepEqual(calls[3][1].PreviewDigest, Array(32).fill(1));
await model.start({ kind: 'task', goal: 'g', task: 'A' }, 'through_task');
assert.equal(calls.filter(([route]) => route.endsWith('/start')).at(-1)[1].Mode, 'through_task');

failure = 'lost';
await model.stop({ kind: 'task', goal: 'g', task: 'A' });
assert.equal(model.command.state, 'pending');
const original = structuredClone(model.command.payload);
failure = 'stale';
await model.retry();
assert.equal(model.command.state, 'pending', 'a later stale response cannot disprove the lost original response');
failure = '';
await model.retry();
assert.deepEqual(calls.filter(([route]) => route.endsWith('/stop')).map(([, body]) => body), [original, original, original]);

projection.Targets[0].Action = 'start';
failure = 'stale';
await model.start({ kind: 'project' });
assert.equal(model.command.state, 'rejected');
assert.match(model.command.reason, /새 미리보기/);

const before = calls.length;
model.freshness = 'stale';
await model.stop({ kind: 'task', goal: 'g', task: 'A' });
assert.equal(calls.length, before, 'stale owner projection suppresses mutation');

model.freshness = 'current';
let releaseBackground;
const backgroundResult = new Promise(resolve => { releaseBackground = resolve; });
const backgroundAPI = model.api;
model.api = async (route, body) => route.endsWith('/query') ? backgroundResult : backgroundAPI(route, body);
const background = model.refresh(true);
assert.equal(model.freshness, 'current', 'background refresh keeps the current owner projection visible');
assert.equal(scopeTargetState(model.projection, { kind: 'task', goal: 'g', task: 'A' }, model).action, 'stop', 'background refresh keeps the current action stable');
const rendersBeforeBackground = renders;
releaseBackground(projection);
await background;
assert.equal(renders, rendersBeforeBackground, 'unchanged background projection keeps the current control DOM');
model.freshness = 'stale';
const rendersBeforeRecovery = renders;
await model.refresh(true);
assert.equal(model.freshness, 'current');
assert.equal(renders, rendersBeforeRecovery + 1, 'unchanged owner data still renders stale-to-current recovery');
console.log('PASS: scoped start/stop owner actions, exact replay and stale suppression');
