import assert from 'node:assert/strict';
import { relations, selectEndpoint, taskIdentity } from './task-graph-model.js';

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
console.log('PASS: transitive Task relations, draft selection and opaque identity');
