import assert from 'node:assert/strict';
import { GateRestartController } from './gate-restart.js';
import { stageLabel, nodeStage } from './task-graph-model.js';
import { createAPI } from './tasks-model.js';

const data = new Map();
globalThis.sessionStorage = { getItem: key => data.get(key), setItem: (key, value) => data.set(key, value) };
const detail = { Run: { Run: 'run', Node: 'gate', Task: 'task' }, Stage: 'structural_gate', EffectState: 'unknown' };
const state = { Snapshot: { Bundle: { Tasks: [{ ID: 'task', Graph: { Revision: { ID: 'graph', Revision: 1 }, Development: { Policy: { MaxRounds: 3 }, Nodes: [{ ID: 'gate', Stage: 'structural_gate', Round: 1, BranchID: 'branch' }] } } }] } }, Nodes: { gate: { LatestRun: 'run' } } };
let calls = [], lose = true, unknown = false;
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route.endsWith('/runtime/query')) return structuredClone(state);
  if (route.endsWith('/integration/query')) return [{ Identity: 'reservation', Round: 1, BranchID: 'branch', Reserved: true }];
  if (route.endsWith('/confirm-stopped')) { if (unknown) throw Error('owner cannot confirm termination'); return { Confirmed: true }; }
  if (route.endsWith('/settle')) return { Reservation: 'reservation', Released: true, Quarantined: [] };
  if (route.endsWith('/reenter')) { if (lose) { lose = false; throw Error('response lost'); } return { Reservation: 'reservation', Prepare: 'fresh-prepare' }; }
  throw Error(`unexpected route ${route}`);
};
const productionAPI = createAPI('', async (route, options) => Response.json(await api(route, JSON.parse(options.body))));
const first = new GateRestartController('p', 'g', 'task', 'run', productionAPI);
await first.restart(detail);
assert.ok(first.pending?.released);
const original = calls.find(([route]) => route.endsWith('/reenter'))[1];
const reopened = new GateRestartController('p', 'g', 'task', 'run', productionAPI);
await reopened.restart(detail);
assert.equal(reopened.complete, true);
assert.deepEqual(calls.filter(([r]) => r.endsWith('/reenter')).map(([,b]) => b), [original, original]);
assert.equal(calls.filter(([r]) => r.endsWith('/settle')).length, 1);
assert.equal(original.MaxRounds, 3, 'recovery must not enlarge allowed rounds');

data.clear(); calls = []; unknown = true;
const blocked = new GateRestartController('p', 'g', 'task', 'run', api);
await blocked.restart(detail);
assert.ok(blocked.pending.confirm);
assert.equal(calls.some(([r]) => r.endsWith('/settle') || r.endsWith('/reenter')), false, 'unconfirmed effects cannot advance');
assert.equal(blocked.complete, undefined);

data.clear(); calls = []; unknown = false;
state.Snapshot.Bundle.Tasks[0].Graph.Development.Policy.MaxRounds = 1;
const exhausted = new GateRestartController('p', 'g', 'task', 'run', api);
await exhausted.restart(detail);
assert.equal(exhausted.pending, null);
assert.equal(calls.some(([r]) => r.endsWith('/confirm-stopped')), false);

// Sealed negative release receipts must not trap recovery forever. Conversely a
// released target with other quarantined resources must not be released twice.
state.Snapshot.Bundle.Tasks[0].Graph.Development.Policy.MaxRounds = 3;
for (const released of [false, true]) {
  data.clear(); calls = []; let refusal = true;
  const changingOwner = async (route, body) => {
    if (route.endsWith('/settle') && refusal) {
      refusal = false; calls.push([route, structuredClone(body)]);
      return { Reservation: 'reservation', Released: released, TargetQuarantined: !released, Quarantined: [{}] };
    }
    return api(route, body);
  };
  const retry = new GateRestartController('p','g','task','run',changingOwner);
  await retry.restart(detail);
  assert.equal(retry.complete, undefined);
  await retry.restart(detail);
  assert.equal(retry.complete, true);
  const releases = calls.filter(([r]) => r.endsWith('/settle')).map(([,b]) => b.CommandID);
  assert.equal(releases.length, released ? 1 : 2);
  if (!released) assert.notEqual(releases[0], releases[1]);
}
for (const [stage, label] of [['structural_gate','구조 검사'],['prepare_integration','통합 준비'],['finalize_implementation','산출물 확정'],['publish_integration','통합 게시'],['development.structural_gate','구조 검사']]) assert.equal(stageLabel(stage), label);
const generated = { ID: 'fresh-round/review', Key: 'fresh-round/review' };
assert.equal(stageLabel(nodeStage({ Development: { Nodes: [{ ID: generated.ID, Stage: 'review' }] } }, generated)), '독립 검토');
data.clear(); calls = [];
state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes[0].Stage = 'review';
const reviewRestart = new GateRestartController('p','g','task','run',productionAPI);
await reviewRestart.restart({ ...detail, Stage: 'review', EffectState: 'settled' });
assert.equal(reviewRestart.complete, true);
assert.equal(calls.some(([r]) => r.endsWith('/confirm-stopped')), false, 'settled Review reuses existing release/reentry without gate confirmation');
data.clear(); calls = [];
const unknownReview = new GateRestartController('p','g','task','run',productionAPI);
await unknownReview.restart({ ...detail, Stage: 'review', EffectState: 'unknown' });
assert.equal(unknownReview.complete, undefined);
assert.equal(calls.some(([r]) => r.endsWith('/settle') || r.endsWith('/confirm-stopped')), false);
console.log('PASS: Gate recovery owner ordering, retained commands after response loss, unknown fence, original round budget and stage labels');
