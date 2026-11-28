import { act } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ApiClient } from './api';
import { ConsoleEvents } from './events';
import { ConsoleStore } from './store';
import { Requests, Stream, VisibilityState, base, runs } from './test-helpers';
const selected = (run?: number) => run === undefined ? '' : `&run=${run}`;

it.each([undefined, 1])('recovers log gaps from consumed Task cursors, buffers live delivery, and deduplicates nested events (run %s)', async run => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  const a = { project: 'A', goal: 'g', task: 't', run }, b = { ...a, project: 'B' };
  store.base(base()); store.base(base('B', 900));
  const releaseA = store.logs.retain(a), releaseB = store.logs.retain(b);
  expect(requests.calls).toHaveLength(0);
  store.setVisible(true); store.base(base()); store.base(base('B', 900));
  expect(requests.calls.map(call => call.path)).toEqual([`/api/log/g/t?after=0${selected(run)}&project=A`, `/api/log/g/t?after=0${selected(run)}&project=B`]);
  store.log({ ...a, after: 60, runs: runs([8]) });
  await act(async () => { requests.calls[0].reply(runs([1, 8], false)); requests.calls[1].reply(runs([20])); });
  expect(store.logs.get(a).after).toBe(8);
  expect(store.logs.get(a).runs[0].events.map(event => event.seq)).toEqual([1, 8]);
  expect(store.logs.get(a).runs[0].open).toBe(false);
  expect(store.logs.get(b).after).toBe(20);
  store.setVisible(false); store.setVisible(true); store.base(base('A', 5000)); store.base(base('B', 6000));
  expect(requests.calls[2].path).toBe(`/api/log/g/t?after=8${selected(run)}&project=A`);
  expect(requests.calls[3].path).toBe(`/api/log/g/t?after=20${selected(run)}&project=B`);
  store.log({ ...a, after: 8000, runs: [{ ...runs([12])[0], gates: [{ run: 2, events: [{ seq: 13 }] }] }] });
  expect(store.logs.get(a).after).toBe(8);
  await act(async () => {
    requests.calls[2].reply([{ ...runs([9, 12])[0], gates: [{ run: 2, events: [{ seq: 13 }] }] }]);
    requests.calls[3].reply(runs([21]));
  });
  expect(store.logs.get(a).after).toBe(13);
  expect(store.logs.get(a).runs[0].events.map(event => event.seq)).toEqual([1, 8, 9, 12]);
  expect(store.logs.get(a).runs[0].gates![0].events).toHaveLength(1);
  store.log({ ...a, after: 9000, runs: runs([14], false) });
  expect(store.logs.get(a).after).toBe(14);
  expect(store.logs.get(b).after).toBe(21);
  releaseA(); releaseB();
});

it.each([undefined, 1])('preserves a failed/aborted gap cursor despite live logs and retries without a polling loop (run %s)', async run => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  const ref = { project: 'A', goal: 'g', task: 't', run };
  const release = store.logs.retain(ref);
  store.setVisible(true); store.base(base());
  await act(async () => requests.calls[0].reply(runs([4])));
  store.base(base()); store.log({ ...ref, after: 80, runs: runs([10]) });
  await act(async () => requests.calls[1].reply({ error: 'failure' }, 500));
  expect(store.logs.get(ref).after).toBe(4);
  expect(store.logs.get(ref).error?.kind).toBe('server');
  expect(requests.calls).toHaveLength(2);
  store.logs.retry(ref);
  expect(requests.calls[2].path).toBe(`/api/log/g/t?after=4${selected(run)}&project=A`);
  store.log({ ...ref, after: 90, runs: runs([11]) });
  store.setVisible(false);
  expect(requests.calls[2].init.signal?.aborted).toBe(true);
  await act(async () => requests.calls[2].reply(runs([6, 10])));
  expect(store.logs.get(ref).after).toBe(4);
  store.setVisible(true); store.base(base());
  expect(requests.calls[3].path).toBe(`/api/log/g/t?after=4${selected(run)}&project=A`);
  await act(async () => requests.calls[3].reply(runs([6, 10, 11], false)));
  expect(store.logs.get(ref).after).toBe(11);
  expect(store.logs.get(ref).runs[0].open).toBe(false);
  release();
  store.log({ ...ref, after: 95, runs: runs([12]) });
  expect(store.logs.get(ref).after).toBe(11);
  const reopen = store.logs.retain(ref);
  expect(requests.calls[4].path).toBe(`/api/log/g/t?after=11${selected(run)}&project=A`);
  await act(async () => requests.calls[4].reply(runs([12])));
  reopen();
});

it.each([undefined, 1])('resynchronizes active logs after a network reconnect with an equal base and ignores old hidden stream delivery (run %s)', async run => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  const visibility = new VisibilityState(), streams: Stream[] = [];
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const release = store.logs.retain({ project: 'A', goal: 'g', task: 't', run }), stop = events.start();
  streams[0].emit('base', base());
  await act(async () => requests.calls[0].reply(runs([3])));
  streams[0].dispatchEvent(new Event('error'));
  streams[0].emit('log', { project: 'A', goal: 'g', task: 't', after: 10, runs: runs([7]) });
  expect(requests.calls).toHaveLength(1);
  streams[0].emit('base', base());
  expect(requests.calls[1].path).toBe(`/api/log/g/t?after=3${selected(run)}&project=A`);
  await act(async () => requests.calls[1].reply(runs([5, 7])));
  visibility.show(false);
  streams[0].emit('log', { project: 'A', goal: 'g', task: 't', after: 99, runs: runs([99]) });
  visibility.show(true); streams[1].emit('base', base());
  expect(requests.calls[2].path).toBe(`/api/log/g/t?after=7${selected(run)}&project=A`);
  await act(async () => requests.calls[2].reply([]));
  release(); stop();
});

it('shares identical run requests while whole-Task and distinct-run subscriptions have isolated rows, cursors and lifetimes', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  const task = { project: 'A', goal: 'g', task: 't' }, a = { ...task, run: 1 }, b = { ...task, run: 2 };
  store.setVisible(true); store.base(base()); store.base(base('B'));
  const whole = store.logs.retain(task), one = store.logs.retain(a), same = store.logs.retain({ ...a }), two = store.logs.retain(b);
  expect(requests.calls.map(call => call.path)).toEqual(['/api/log/g/t?after=0&project=A', '/api/log/g/t?after=0&run=1&project=A', '/api/log/g/t?after=0&run=2&project=A']);
  store.log({ ...task, after: 5000, runs: [{ run: 1, events: [{ seq: 3 }] }, { run: 2, events: [{ seq: 40 }] }] });
  expect(store.logs.get(a).after).toBe(0); // Gap pushes cannot skip the initial read.
  await act(async () => requests.calls.forEach(call => call.reply([{ run: 1, events: [{ seq: 1 }, { seq: 3 }] }, { run: 2, events: [{ seq: 20 }] }])));
  expect(store.logs.get(a).runs.map(run => run.run)).toEqual([1]); expect(store.logs.get(a).after).toBe(3);
  expect(store.logs.get(b).runs.map(run => run.run)).toEqual([2]); expect(store.logs.get(b).after).toBe(40);
  expect(store.logs.get(task).runs.map(run => run.run)).toEqual([1, 2]);
  const before = store.logs.get(a);
  store.log({ ...task, after: 10000, runs: [{ run: 2, events: [{ seq: 50 }] }] });
  store.log({ ...task, project: 'B', after: 10000, runs: [{ run: 1, events: [{ seq: 90 }] }] });
  store.log({ ...task, task: 'other', after: 10000, runs: [{ run: 1, events: [{ seq: 90 }] }] });
  expect(store.logs.get(a)).toBe(before); expect(store.logs.get(b).after).toBe(50);
  store.base(base()); one(); expect(requests.calls[4].init.signal?.aborted).toBe(false);
  same(); expect(requests.calls[4].init.signal?.aborted).toBe(true);
  await act(async () => requests.calls[4].reply([{ run: 1, events: [{ seq: 60 }] }]));
  expect(store.logs.get(a).after).toBe(3);
  whole(); two();
});

it('fetches and pushes design logs through /api/design/log without mixing with task logs', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  const design7 = { project: 'A', design: true as const, run: 7 };
  const design8 = { project: 'A', design: true as const, run: 8 };
  const taskRef = { project: 'A', goal: 'g', task: 't', run: 7 };
  store.setVisible(true); store.base(base());
  const r7 = store.logs.retain(design7), r8 = store.logs.retain(design8), rt = store.logs.retain(taskRef);
  expect(requests.calls.map(call => call.path)).toEqual([
    '/api/design/log?run=7&after=0&project=A',
    '/api/design/log?run=8&after=0&project=A',
    '/api/log/g/t?after=0&run=7&project=A',
  ]);
  await act(async () => {
    requests.calls[0].reply([{ run: 7, events: [{ seq: 2 }] }]);
    requests.calls[1].reply([{ run: 8, events: [{ seq: 5 }] }]);
    requests.calls[2].reply([{ run: 7, events: [{ seq: 1 }] }]);
  });
  store.log({ project: 'A', design: true, after: 10, runs: [{ run: 7, events: [{ seq: 9 }] }] });
  expect(store.logs.get(design7).after).toBe(9);
  expect(store.logs.get(design8).after).toBe(5);
  expect(store.logs.get(taskRef).after).toBe(1);
  // A task-keyed push must never deliver into a design log subscription.
  store.log({ project: 'A', goal: 'theora-designer', task: 'designer', after: 20, runs: [{ run: 7, events: [{ seq: 20 }] }] });
  expect(store.logs.get(design7).after).toBe(9);
  r7(); r8(); rt();
});
