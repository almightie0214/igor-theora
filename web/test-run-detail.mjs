import { eventLabel } from './run-evidence.js';
import assert from 'node:assert/strict';
import { RunDetailController, runLabel } from './run-detail-model.js';
const run = (Run, Ordinal = 1) => ({ Run, Task: 't', Node: 'n', Graph: 'eg', Revision: 1, Ordinal, State: 'succeeded' });
const old = run('old'), current = run('current', 2);
const projection = () => ({ Cursor: { Project: 'p', Goal: 'g' }, Flow: { Status: 'ok', Data: { Runtime: { Snapshot: { Bundle: { Project: 'p', ID: 'g', Graph: { ID: 'gg', Revision: 1 } } }, Nodes: { n: { LatestRun: 'current' } } }, Runs: [old, current] } }, Studio: { Status: 'ok', Data: { Runs: [{ ID: 'a-old', NodeRun: 'old', Goal: 'g', Task: 't', Node: 'n' }, { ID: 'foreign', NodeRun: 'old', Goal: 'other', Task: 't', Node: 'n' }] } } });
let release, delay = false;
const requests = [];
const api = async (route, q) => {
 requests.push([route, q]);
 if (route === '/api/execution/query') return projection();
 if (route === '/api/run/query') { if (q.Run === 'current' && delay) return new Promise(resolve => { release = resolve; }); return { Project: 'p', Goal: 'g', Run: q.Run === 'current' ? current : old, Stage: 'review', Round: 3, Artifacts: [] }; }
 if (route === '/api/run/agent/query') return { Manifest: { ID: q.Agent, NodeRun: q.Run, Goal: 'g', Task: 't', Node: 'n' }, Events: [{ Sequence: 1, Run: q.Agent }], Next: 1, More: q.After === 0 };
 if (route === '/api/run/checkpoints/query') return { Run: q.Agent, Entries: [{ Step: q.Step === null ? 0 : 1 }], Next: q.Step === null ? 0 : 1, More: q.Step === null };
 throw Error(route);
};
const m = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 1 }, api);
await m.refresh();
assert.equal(m.runs.length, 2);
assert.equal(m.selected, 'current', 'first visit automatically selects the latest attempt');
delay = true;
const pending = m.select('current');
await m.select('old');
release({ Project: 'p', Goal: 'g', Run: current });
await pending;
assert.equal(m.detail.Run.Run, 'old', 'late current receipt must not overwrite historical selection');
assert.equal(m.agents.length, 1);
assert.match(runLabel(old, m.projection), /과거/);
assert.match(runLabel(current, m.projection), /최신 시도/);
await m.selectAgent('a-old');
await m.moreEvents();
assert.equal(m.agent.Events.length, 1, 'duplicate evidence page is deduplicated');
assert.equal(m.agent.More, false);
await m.checkpointsPage(true);
await m.checkpointsPage();
assert.deepEqual(m.checkpoints.Entries.map(e => e.Step), [0, 1]);
assert.deepEqual(requests.filter(([r]) => r === '/api/run/checkpoints/query').map(([, q]) => q.Step), [null, 0]);
await m.refresh();
assert.equal(m.selected, 'old', 'refresh preserves explicit history selection');
assert.ok(requests.every(([route]) => route.endsWith('/query')));
const bad = new RunDetailController('p', 'g', 't', { ID: 'gg', Revision: 2 }, api);
await bad.refresh();
assert.match(bad.error, /revision/);
assert.equal(bad.runs.length, 0);
console.log('Run detail identity, history, pagination and late-response tests passed');

// Node IDs are not a clock: a parked early-sorting node outranks a successful
// late-sorting node when no Run is currently running.
const multi = projection();
multi.Flow.Data.Runs = [{ ...current, Run: 'waiting', Node: 'a', State: 'suspended' }, { ...old, Run: 'done', Node: 'z' }];
multi.Flow.Data.Runtime.Nodes = { a: { LatestRun: 'waiting' }, z: { LatestRun: 'done' } };
multi.Flow.Data.Runtime.Frontier = { Nodes: { a: { State: 'parked' }, z: { State: 'succeeded' } } };
multi.Studio.Data.Runs = [];
const initial = new RunDetailController('p2', 'g', 't', { ID: 'gg', Revision: 1 }, async (route, q) => {
  multi.Flow.Data.Runtime.Snapshot.Bundle.Project = 'p2';
  if (route === '/api/execution/query') return multi;
  return { Project: 'p2', Goal: 'g', Run: multi.Flow.Data.Runs.find(r => r.Run === q.Run) };
});
await initial.refresh();
assert.equal(initial.selected, 'waiting');
await initial.select('done');
await initial.refresh();
assert.equal(initial.selected, 'done', 'explicit historical selection outranks automatic current selection');

assert.equal(eventLabel({Kind:'constructor'}), '진행 기록');
assert.equal(eventLabel({Kind:'unknown_diagnostic'}), '진행 기록');
