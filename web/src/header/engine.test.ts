import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../app/language';
import { ApiClient, ConsoleStore } from '../data';
import { base, deferred } from '../data/test-helpers';
import { Actions } from './actions';
import { EngineControl, engineLabel, workingProjects } from './engine';
import type { EngineClock } from './engine';

beforeEach(() => applyLanguage({ langCode: 'ko', languages: [],
  t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) }));

it.each([
  [undefined, '상태 확인 불가'], [{ error: 'unreadable', state: 'running' }, '상태 확인 불가'],
  [{ state: 'stopped', restarting: true }, '엔진 꺼짐'], [{ state: 'stopped', parent_restart_required: true }, '엔진 꺼짐 · 엔진을 다시 켜야 합니다'],
  [{ state: 'running', restarting: true }, '엔진 재시작 중'], [{ state: 'running', rebuild: { stage: 'ready' } }, '엔진 재시작 대기 중'],
  [{ state: 'running', rebuild: { stage: 'failed' } }, '엔진 실행 중'],
  [{ state: 'running', preparing: { done: 0, total: 0 } }, '준비 중...'], [{ state: 'running', preparing: { done: 1, total: 4 } }, '준비 중... 1/4'],
])('uses engine state precedence for %o', (engine, label) => {
  expect(engineLabel(engine)).toBe(label); expect(workingProjects(engine)).toEqual([]);
});
it('stops admission timers while hidden, checks its deadline on return and recovers after request rejection', async () => {
  const response = deferred<Response>(); const store = new ConsoleStore(new ApiClient(() => response.promise)); store.base(base()); store.setVisible(true);
  const actions = new Actions(store.api); actions.posted('engine-stop'); let now = 0;
  const timers = new Set<() => void>();
  const clock: EngineClock = { now: () => now, set: fn => { timers.add(fn); return fn; }, clear: timer => { timers.delete(timer as () => void); } };
  const control = new EngineControl(store, actions, clock), stop = control.start();
  const writing = control.request('engine-stop'); expect(timers.size).toBe(1);
  store.setVisible(false); expect(timers.size).toBe(0); now = 30001; store.setVisible(true);
  expect(control.getSnapshot().pending).toBeNull(); expect(control.getSnapshot().error).toBe('엔진 상태가 아직 바뀌지 않았습니다');
  response.resolve(new Response(JSON.stringify({ error: 'rejected' }), { status: 409 })); await writing;
  expect(control.getSnapshot().error).toBe('rejected'); stop();
});
it('registers named actions once, blocks duplicate writes, keeps explicit targets and unlocks after errors', async () => {
  const response = deferred<Response>(), calls: string[] = [];
  const actions = new Actions(new ApiClient(path => { calls.push(path); return response.promise; }));
  const unregister = actions.posted('goal-stop'); expect(() => actions.posted('goal-stop')).toThrow('already registered');
  const first = actions.run('goal-stop', { project: 'B', body: { goal: 'g' } }); await actions.run('goal-stop', { project: 'A' });
  response.resolve(new Response(JSON.stringify({ error: 'rejected' }), { status: 409 })); await expect(first).rejects.toThrow('rejected');
  expect(calls).toEqual(['/goal/stop?project=B']); unregister(); actions.register('local', () => 'done');
  expect(await actions.run('local')).toBe('done'); expect(await actions.run('absent')).toBeUndefined();
});
it('tracks engine action busy state per action, deduplicates same action, and explains cross-action conflicts', async () => {
  const startReply = deferred<Response>(), restartReply = deferred<Response>(), calls: string[] = [];
  const store = new ConsoleStore(new ApiClient(path => {
    calls.push(path);
    if (path === '/engine/start') return startReply.promise;
    if (path === '/ui/restart') return restartReply.promise;
    return Promise.resolve(new Response('{}'));
  }));
  store.base(base()); store.rows({ source: 'A', engine: { state: 'stopped' } }); store.setVisible(true);
  const actions = new Actions(store.api);
  ['engine-start', 'engine-stop', 'ui-stop', 'ui-restart'].forEach(name => actions.posted(name));
  const control = new EngineControl(store, actions), stop = control.start();
  const starting = control.request('engine-start');
  await control.request('engine-start');
  expect(calls).toEqual(['/engine/start']);
  await control.request('ui-restart');
  expect(calls).toEqual(['/engine/start']);
  expect(control.getSnapshot().notice?.message).toBe('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.');
  startReply.resolve(new Response('{}')); await starting;
  // Still awaiting SSE home-engine observation: UI restart remains blocked with reason.
  await control.request('ui-restart');
  expect(calls).toEqual(['/engine/start']);
  expect(control.getSnapshot().notice?.message).toBe('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.');
  store.rows({ source: 'A', engine: { state: 'running' } });
  expect(control.getSnapshot().pending).toBeNull();

  const restarting = control.request('ui-restart');
  await control.request('ui-restart');
  await control.request('engine-stop');
  expect(calls).toEqual(['/engine/start', '/ui/restart']);
  expect(control.getSnapshot().notice?.message).toBe('UI 재시작 진행 중에는 엔진 끄기 동작을 실행할 수 없습니다.');
  restartReply.resolve(new Response('{}')); await restarting;
  stop();
});

it('emits per-key recovery only for the succeeded action without clearing unrelated errors or conflicts', async () => {
  const startReply = deferred<Response>();
  let restartStatus = 500, stopUiStatus = 500;
  const store = new ConsoleStore(new ApiClient(async path => {
    if (path === '/engine/start') return startReply.promise;
    if (path === '/ui/restart') return new Response(JSON.stringify(restartStatus === 200 ? {} : { error: 'restart err' }), { status: restartStatus });
    if (path === '/ui/stop') return new Response(JSON.stringify(stopUiStatus === 200 ? {} : { error: 'ui-stop err' }), { status: stopUiStatus });
    return new Response('{}');
  }));
  store.base(base()); store.rows({ source: 'A', engine: { state: 'stopped' } }); store.setVisible(true);
  const actions = new Actions(store.api);
  ['engine-start', 'engine-stop', 'ui-stop', 'ui-restart'].forEach(name => actions.posted(name));
  const control = new EngineControl(store, actions), stop = control.start();

  await control.request('ui-restart');
  expect(control.getSnapshot().notice).toMatchObject({ key: 'ui-restart', message: 'restart err', kind: 'error' });
  expect(control.getSnapshot().cleared).toBeNull();

  // Conflict during engine-start produces engine-conflict; finishing engine-start emits cleared:'engine' only.
  const starting = control.request('engine-start');
  await control.request('ui-restart');
  expect(control.getSnapshot().notice?.key).toBe('engine-conflict');
  startReply.resolve(new Response('{}')); await starting;
  store.rows({ source: 'A', engine: { state: 'running' } });
  expect(control.getSnapshot().cleared).toMatchObject({ key: 'engine' });

  // Succeeding ui-restart emits cleared:'ui-restart'; failing then succeeding ui-stop uses key 'ui-stop'.
  restartStatus = 200;
  await control.request('ui-restart');
  expect(control.getSnapshot().cleared).toMatchObject({ key: 'ui-restart' });

  await control.request('ui-stop');
  expect(control.getSnapshot().notice).toMatchObject({ key: 'ui-stop', message: 'ui-stop err', kind: 'error' });
  stopUiStatus = 200;
  await control.request('ui-stop');
  expect(control.getSnapshot().cleared).toMatchObject({ key: 'ui-stop' });
  stop();
});
