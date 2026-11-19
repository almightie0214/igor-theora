import { expect, it } from 'vitest';
import { ApiClient, ConsoleStore } from '../data';
import { base, deferred } from '../data/test-helpers';
import { Actions } from './actions';
import { EngineControl, engineLabel, workingProjects } from './engine';
import type { EngineClock } from './engine';

it.each([
  [undefined, '상태 확인 불가'], [{ error: 'unreadable', state: 'running' }, '상태 확인 불가'],
  [{ state: 'stopped', restarting: true }, '엔진 꺼짐'], [{ state: 'stopped', parent_restart_required: true }, '엔진 꺼짐 · 엔진을 다시 켜야 합니다'],
  [{ state: 'running', restarting: true }, '엔진 재시작 중'], [{ state: 'running', rebuild: { stage: 'ready' } }, '엔진 재시작 대기 중'],
  [{ state: 'running', rebuild: { stage: 'failed' } }, '엔진 실행 중'],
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
