import assert from 'node:assert/strict';
import { AuthoringCase } from './authoring-case-model.js';

const saved = new Map();
const storage = { getItem: key => saved.get(key), setItem: (key, value) => saved.set(key, value) };
const calls = [];
let revision, approved = false, lost = true, refreshed = 0;
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route.endsWith('/templates')) return { RegistrationKey: 'ab'.repeat(32), Templates: [{ ID: 'development', TaskContentTemplate: 'Task requirements' }] };
  if (route === '/api/crew/current') return { Registry: { Agents: [{ ID: 'reviewer', Role: 'reviewer' }] } };
  if (route.endsWith('/case/save')) {
    const result = structuredClone(body);
    result.Draft.Tasks = result.Draft.Tasks.map(task => ({ Key: task.Key, Title: task.Title, Content: task.Content, SourceGoalRevision: task.SourceGoalRevision, Predecessors: task.Predecessors }));
    return revision = { ...result, Revision: body.ExpectedRevision + 1, Digest: Array(32).fill(1) };
  }
  if (route.endsWith('/case/prepare')) return { Errors: [], Preparation: { Decision: 'decision', CommandDigest: Array(32).fill(2), Request: { Target: 'repo/main' }, Command: { Bundle: { Tasks: [] } } } };
  if (route.endsWith('/case/receipt')) return { Approved: approved };
  if (route.endsWith('/case/approve')) { approved = true; return { Approved: true }; }
  if (route.endsWith('/case/publish')) { if (lost) throw Error('lost after commit'); return { Receipt: { GoalID: 'goal', Graph: { ID: 'graph' } } }; }
  if (route.endsWith('/case/projection')) return { Parallel: [], Units: [], ClaimCandidates: [] };
  throw Error(`unexpected ${route}`);
};
let model = new AuthoringCase('project', api, () => {}, () => refreshed++, storage);
await model.load();
model.workflow.Input = 'A then B';
model.draft.Title = 'Final edited Goal';
Object.assign(model.draft.Tasks[0], { Title: 'A', Content: 'Build A' });
model.draft.Tasks.push({ ...model.newTask(), Title: 'B', Content: 'Build B', Predecessors: [model.draft.Tasks[0].Key] });
const key = model.draft.Tasks[0].Key;
model.draft.Tasks.reverse();
await model.preview();
assert.equal(model.state, 'review');
assert.equal(calls.filter(([route]) => route.endsWith('/case/save')).length, 1, 'server JSON field order must not create another revision');
assert.equal(revision.Draft.Tasks[0].Predecessors[0], key, 'reordering must preserve predecessor identity');
assert.equal(calls.some(([route]) => route.endsWith('/case/approve')), false);
await model.publish();
assert.equal(model.state, 'pending');
const original = calls.find(([route]) => route.endsWith('/case/publish'))[1];
model = new AuthoringCase('project', api, () => {}, () => refreshed++, storage);
assert.equal(model.state, 'pending');
lost = false;
await model.publish();
assert.equal(model.state, 'accepted');
assert.equal(refreshed, 1);
assert.deepEqual(calls.filter(([route]) => route.endsWith('/case/publish')).map(([, body]) => body), [original, original]);
assert.equal(calls.filter(([route]) => route.endsWith('/case/approve')).length, 1, 'lost publish must query stored approval');
assert.equal(calls.some(([route]) => /execution.*start|wake/.test(route)), false, 'publish does not start');

await model.newDraft();
model.workflow.Input = 'a request'; model.workflow.Agent = 'reviewer';
let generated = 0;
model.api = async (route, body) => {
  if (route.endsWith('/call/generate')) { generated++; throw Error('transport lost'); }
  if (route.endsWith('/call/query')) return { CallID: 'call', State: 'response_unknown' };
  return api(route, body);
};
await model.generate();
await model.generate();
await model.queryCall();
assert.equal(generated, 1, 'unknown cannot silently produce another call');
assert.equal(model.workflow.call.State, 'response_unknown');
assert.match(model.message, /미확정/);
console.log('PASS: stable Task keys, exact approval, durable publish retry, no Start, unknown model call recovery');

const originalRequest = structuredClone(model.workflow.callRequest);
model.workflow.call = undefined;
model.api = async (route, body) => {
  assert.equal(route, '/api/authoring/call/generate');
  assert.deepEqual(body, originalRequest);
  return { CallID: 'call', State: 'completed', Proposal: { Goal: { Title: 'Proposal', Description: '' }, Tasks: [{ Key: 'a', Title: 'A', Content: 'body', Predecessors: null }] } };
};
await model.resumeCall(); model.adoptProposal();
assert.deepEqual(model.draft.Tasks[0].Predecessors, []);

model.state = 'review';
model.workflow.preparation = { Decision: 'B', CommandDigest: [2] };
model.workflow.reviewDraft = { Title: 'Candidate B', Tasks: [] };
const prior = { Decision: 'A', CommandDigest: [1], Command: { Bundle: { Objective: 'Candidate A', Tasks: [{ ID: 'a', Objective: 'A', Description: 'original' }], Edges: [] } } };
const attempts = [];
model.api = async (route, body) => {
  if (route.endsWith('/receipt')) return { Approved: true };
  if (route.endsWith('/publish')) { attempts.push(body); return attempts.length === 1 ? { RecoveringPriorRegistration: true, Preparation: prior } : { Receipt: { GoalID: 'goal-A', Graph: { ID: 'graph-A' } } }; }
  if (route.endsWith('/projection')) return {};
  throw Error(route);
};
await model.publish();
assert.equal(model.state, 'pending');
assert.equal(model.workflow.preparation.Decision, 'A');
assert.equal(model.workflow.reviewDraft.Title, 'Candidate A');
await model.publish();
assert.equal(model.state, 'accepted');
assert.equal(attempts[1].Decision, 'A');
assert.deepEqual(attempts[1].CommandDigest, [1]);
assert.match(model.message, /이후 후보는 등록하지 않았습니다/);
console.log('PASS: original model request recovery, nullable predecessors, original registration candidate recovery');
