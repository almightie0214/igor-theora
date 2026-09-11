import assert from 'node:assert/strict';
import { relations, selectEndpoint, taskIdentity, runtimeReasons } from './task-graph-model.js';

const bundle = { ID: 'g', Tasks: ['a', 'b', 'c', 'd', 'e'].map(ID => ({ ID })), Edges: [
  { From: 'a', To: 'b' }, { From: 'a', To: 'c' }, { From: 'b', To: 'd' },
] };
assert.deepEqual(relations(bundle, 'b'), { before: ['a'], after: ['d'], parallel: ['c', 'e'] });
assert.deepEqual(relations(bundle, 'd').before, ['a', 'b']);
const selected = new Set();
const a = taskIdentity('g', 'a'), b = taskIdentity('g', 'b');
selectEndpoint(selected, a); selectEndpoint(selected, a);
assert.deepEqual([...selected], [], 'repeated checkbox activation deselects');
selectEndpoint(selected, a); selectEndpoint(selected, b); assert.equal(selected.size, 2);
selectEndpoint(selected, a); assert.deepEqual([...selected], [b]);
assert.notEqual(taskIdentity('g/a', 'b'), taskIdentity('g', 'a/b'));
assert.deepEqual(runtimeReasons({ Frontier: { Nodes: { n: { Task: 'b', Reasons: [{ Code: 'capacity_wait' }] } } }, Nodes: { n: { Reasons: [{ Code: 'resource_wait' }] } } }, 'b'), ['capacity_wait', 'resource_wait']);
console.log('PASS: transitive Task relations, draft selection, opaque identity, owner reasons');
