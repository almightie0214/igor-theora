import assert from 'node:assert/strict';
import { graphLayers, predecessorTasks, sortTasks, taskIdentity } from './task-graph-model.js';

const bundle = { ID: 'g', Tasks: ['a', 'b', 'c', 'd', 'e'].map(ID => ({ ID })), Edges: [
  { From: 'a', To: 'b' }, { From: 'a', To: 'c' }, { From: 'b', To: 'd' },
] };
assert.deepEqual(graphLayers(bundle).map(layer => layer.map(task => task.ID)), [['a', 'e'], ['b', 'c'], ['d']]);
assert.deepEqual([...predecessorTasks(bundle, 'd')].sort(), ['a', 'b']);
assert.deepEqual([...predecessorTasks(bundle, 'e')], []);
assert.deepEqual(sortTasks([{ ID: 't10', Key: 'T10' }, { ID: 't2', Key: 'T2' }, { ID: 't1', Key: 'T1' }]).map(task => task.Key), ['T1', 'T2', 'T10']);
assert.notEqual(taskIdentity('g/a', 'b'), taskIdentity('g', 'a/b'));
console.log('PASS: Task dependency layers and opaque identity');
