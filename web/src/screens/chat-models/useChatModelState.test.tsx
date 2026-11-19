import { StrictMode } from 'react';
import type { ReactNode } from 'react';
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { ApiClient } from '../../data/api';
import { ConsoleDataProvider } from '../../data/context';
import { ConsoleStore } from '../../data/store';
import { modelOptions } from './model-calc';
import { useChatModelState } from './useChatModelState';
import type { ChatModelInput } from './useChatModelState';
import type { ModelChoice, ModelSettings } from './types';

afterEach(cleanup);
const first: ModelChoice = { provider: 'codex', model: 'first', effort: 'high', context_tokens: 12000 };
const last: ModelChoice = { provider: 'claude', model: 'last', effort: 'low' };
const settings: ModelSettings = {
  roles: { reviewer: [first] }, design_model: last,
  models: {
    codex: [{ id: 'first', reasoning_efforts: ['low', 'high'], service_tiers: [{ id: 'priority' }] }],
    claude: [{ id: 'last', reasoning_efforts: ['low', 'high'], service_tiers: [{ id: 'priority' }] }],
  },
};
function deferred<T>() {
  let resolve!: (value: T) => void, reject!: (reason: Error) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
function setup(input: ChatModelInput = { chat: 0, source: 'A', settings }) {
  const requests: { path: string; init: RequestInit; response: ReturnType<typeof deferred<Response>> }[] = [];
  const api = new ApiClient((path, init) => {
    const response = deferred<Response>();
    requests.push({ path, init, response });
    return response.promise;
  });
  const store = new ConsoleStore(api);
  const wrapper = ({ children }: { children: ReactNode }) => <StrictMode><ConsoleDataProvider store={store}>{children}</ConsoleDataProvider></StrictMode>;
  const hook = renderHook(props => useChatModelState(props), { initialProps: input, wrapper });
  const reply = async (index: number, model: ModelChoice, status = 200) => {
    await act(async () => { requests[index].response.resolve(new Response(JSON.stringify({ model, error: status === 200 ? undefined : '저장 거절' }), { status })); });
  };
  return { ...hook, api, requests, reply };
}
const body = (request: { init: RequestInit }) => JSON.parse(String(request.init.body));

it('새 대화는 설정 도착 때 선택을 고정하고 읽기·검색·프로젝트 전환으로 쓰지 않는다', () => {
  const { result, rerender, requests } = setup({ chat: 0, source: '', settings: null });
  expect(result.current.model).toBeNull();
  rerender({ chat: 0, source: 'A', settings });
  expect(result.current).toMatchObject({ model: last, dirty: true, saving: 0, error: null });
  rerender({ chat: 0, source: 'B', settings: { ...settings, design_model: first } });
  expect(result.current.model).toEqual(last);
  expect(modelOptions([{ id: 'claude', name: 'Claude', connected: true }], settings.models, result.current.model, 'last')[0].options[0].selected).toBe(true);
  expect(requests).toHaveLength(0);
});

it('기존 대화는 도착한 room만 읽고 clean 상태의 갱신은 반영하되 편집 중에는 보존한다', () => {
  const input: ChatModelInput = { chat: 7, source: 'A', settings };
  const { result, rerender, requests } = setup(input);
  expect(result.current.model).toBeNull();
  rerender({ ...input, room: { model: first } });
  expect(result.current).toMatchObject({ model: first, dirty: false });
  rerender({ ...input, room: { model: first }, editing: true });
  rerender({ ...input, room: { model: last }, editing: true, settings: { ...settings, design_model: last } });
  expect(result.current.model).toEqual(first);
  rerender({ ...input, room: { model: last }, editing: false });
  expect(result.current.model).toEqual(last);
  rerender({ ...input, room: { model: null } });
  expect(result.current.model).toEqual(first);
  expect(requests).toHaveLength(0);
});

it.each([false, true])('명시 조작마다 직렬 저장하고 서버 확정값을 사용한다 (편집 %s)', async editing => {
  const input: ChatModelInput = { chat: 7, source: 'A', settings, room: { model: first } };
  const { result, requests, reply, rerender } = setup(input);
  await act(async () => {
    result.current.selectModel(last);
    result.current.selectEffort(1);
    result.current.toggleFast();
  });
  expect(result.current).toMatchObject({ dirty: true, saving: 3, model: { ...last, effort: 'high', service_tier: 'priority', context_tokens: 0 } });
  expect(requests).toHaveLength(1);
  expect(requests[0].path).toBe('/design/model?project=A');
  expect(requests[0].init.method).toBe('POST');
  expect(body(requests[0])).toEqual({ chat: 7, model: { ...last, effort: 'high', service_tier: '', context_tokens: 0 } });
  rerender({ ...input, editing, room: { model: { ...first, effort: 'low' } } });
  expect(result.current.model?.provider).toBe('claude');
  const waiting = result.current.waitForWrites();
  await reply(0, { ...last, context_tokens: 111 });
  expect(requests).toHaveLength(2);
  expect(result.current.model?.effort).toBe('high');
  expect(result.current.saving).toBe(2);
  expect(body(requests[1]).model).toEqual({ ...last, effort: 'high', service_tier: '', context_tokens: 0 });
  await reply(1, { ...last, effort: 'high', context_tokens: 222 });
  expect(requests).toHaveLength(3);
  expect(body(requests[2]).model).toEqual({ ...last, effort: 'high', service_tier: 'priority', context_tokens: 0 });
  const confirmed = { ...last, effort: 'high', service_tier: 'priority', context_tokens: 333 };
  await reply(2, confirmed);
  expect(await waiting).toBe(true);
  expect(result.current).toMatchObject({ model: confirmed, dirty: false, saving: 0, error: null });
  rerender({ ...input, room: { model: { ...first, effort: 'low' } } });
  expect(result.current.model).toEqual(confirmed);
});

it.each([400, 409, 404, 500, 0])('저장 실패 %s는 선택과 dirty를 보존하고 기존 오류 경로로 보고한 뒤 재선택으로 복구한다', async status => {
  const input: ChatModelInput = { chat: 7, source: 'A', settings, room: { model: first } };
  const { result, requests, reply, rerender, api } = setup(input);
  await act(async () => { result.current.selectEffort(0); });
  const picked = result.current.model;
  if (status) await reply(0, first, status);
  else await act(async () => { requests[0].response.reject(new Error('연결 실패')); });
  expect(result.current.model).toEqual(picked);
  expect(result.current).toMatchObject({ dirty: true, saving: 0 });
  expect(result.current.error?.message).toBe(status ? '저장 거절' : '연결 실패');
  expect(api.errors.getSnapshot().area?.error).toBe(result.current.error);
  expect(await result.current.waitForWrites()).toBe(false);
  rerender({ ...input, room: { model: last } });
  expect(result.current.model).toEqual(picked);
  await act(async () => { result.current.toggleFast(); });
  expect(result.current.error).toBeNull();
  expect(requests).toHaveLength(2);
  await reply(1, { ...picked!, service_tier: 'priority', context_tokens: 999 });
  expect(result.current).toMatchObject({ dirty: false, saving: 0, error: null });
  expect(await result.current.waitForWrites()).toBe(true);
});

it('더 오래된 선택의 거절이 최신 선택의 오류·모델을 바꾸거나 직렬 큐를 끊지 않는다', async () => {
  const { result, requests, reply, api } = setup();
  await act(async () => { result.current.selectModel(first); result.current.selectEffort(0); });
  await reply(0, first, 409);
  expect(requests).toHaveLength(2);
  expect(result.current).toMatchObject({ model: { ...first, effort: 'low', context_tokens: 0 }, error: null, saving: 1 });
  expect(api.errors.getSnapshot().notices).toHaveLength(0);
  await reply(1, { ...first, effort: 'low', context_tokens: 999 });
  expect(result.current).toMatchObject({ model: { ...first, effort: 'low', context_tokens: 999 }, dirty: true, saving: 0 });
});

it.each([
  { name: '다른 대화', chat: 8, source: 'A' },
  { name: '같은 id의 다른 출처', chat: 7, source: 'B' },
])('$name 이동 후 돌아와도 이전 방문의 성공·실패를 적용하지 않는다', async target => {
  const input: ChatModelInput = { chat: 7, source: 'A', settings, room: { model: first } };
  const { result, rerender, reply, requests, api } = setup(input);
  await act(async () => { result.current.selectEffort(0); result.current.toggleFast(); });
  const waiting = result.current.waitForWrites();
  rerender({ ...input, ...target, room: { model: last } });
  expect(result.current).toMatchObject({ model: last, dirty: false, saving: 0, error: null });
  rerender(input);
  await reply(0, { ...last, context_tokens: 999 });
  expect(result.current.model).toEqual(first);
  expect(requests).toHaveLength(2);
  await reply(1, last, 500);
  expect(result.current).toMatchObject({ model: first, dirty: false, saving: 0, error: null });
  expect(await waiting).toBe(false);
  expect(api.errors.getSnapshot().notices).toHaveLength(0);
});

it.each([200, 500])('새 대화의 프로젝트 이동은 선택을 보존하지만 이전 출처의 저장 응답 %s는 격리한다', async status => {
  const { result, rerender, reply, requests, api } = setup();
  await act(async () => { result.current.selectModel(first); });
  const picked = result.current.model;
  rerender({ chat: 0, source: 'B', settings: { ...settings, design_model: last } });
  expect(result.current.model).toEqual(picked);
  await reply(0, { ...first, effort: 'max', context_tokens: 999 }, status);
  expect(result.current).toMatchObject({ model: picked, saving: 0, dirty: true, error: null });
  expect(api.errors.getSnapshot().notices).toHaveLength(0);
  await act(async () => { result.current.selectEffort(0); });
  expect(result.current.model?.effort).toBe('low');
  expect(result.current.saving).toBe(1);
  expect(requests[1].path).toBe('/design/model?project=B');
  expect(body(requests[1]).chat).toBe(0);
  const confirmed = { ...first, effort: 'low', context_tokens: 222 };
  await reply(1, confirmed);
  expect(result.current).toMatchObject({ model: confirmed, dirty: true, saving: 0 });
  rerender({ chat: 9, source: 'B', settings, room: { model: last } });
  expect(result.current.model).toEqual(last);
  rerender({ chat: 0, source: 'B', settings: { ...settings, design_model: confirmed } });
  expect(result.current.model).toEqual(confirmed);
});

it.each([200, 500])('다음 새 대화의 서버 시작값은 성공 선택을 대체하고 실패 선택은 한 번만 보존한다 (%s)', async status => {
  const input: ChatModelInput = { chat: 7, source: 'A', settings, room: { model: first } };
  const { result, rerender, reply, requests } = setup(input);
  await act(async () => { result.current.selectModel(first); });
  await reply(0, first, status);
  await result.current.waitForWrites();
  const picked = result.current.model;
  const read = deferred<ModelSettings>();
  const selectionVersion = result.current.selectionVersion;
  const moving = read.promise.then(config => rerender({ chat: 0, source: 'A', settings: config, startRead: { selectionVersion } }));
  await act(async () => { read.resolve({ ...settings, design_model: last }); await moving; });
  expect(result.current.model).toEqual(status === 200 ? last : picked);
  rerender(input);
  const nextRead = deferred<ModelSettings>();
  const startingAgain = nextRead.promise.then(config => rerender({ chat: 0, source: 'A', settings: config }));
  await act(async () => { nextRead.resolve({ ...settings, design_model: last }); await startingAgain; });
  expect(result.current.model).toEqual(last);
  expect(requests).toHaveLength(1);
});

it.each(['none', 'pending', 'saved', 'failed'] as const)('지연된 시작 설정보다 뒤의 로컬 선택만 시작값을 소유한다 (%s)', async outcome => {
  const input: ChatModelInput = { chat: 7, source: 'A', settings, room: { model: first } };
  const { result, rerender, reply, requests } = setup(input);
  await result.current.waitForWrites();
  const selectionVersion = result.current.selectionVersion;
  const read = deferred<ModelSettings>();
  const moving = read.promise.then(config => rerender({ chat: 0, source: 'A', settings: config, startRead: { selectionVersion } }));
  if (outcome !== 'none') await act(async () => { result.current.selectModel(first); });
  const picked = result.current.model;
  if (outcome === 'saved') await reply(0, first);
  if (outcome === 'failed') await reply(0, first, 500);
  await act(async () => { read.resolve({ ...settings, design_model: last }); await moving; });
  expect(result.current.model).toEqual(outcome === 'none' ? last : outcome === 'saved' ? first : picked);
  expect(result.current.dirty).toBe(true);
  if (outcome === 'pending') {
    await reply(0, { ...first, context_tokens: 999 });
    expect(result.current.model).toEqual(picked);
  }
  rerender(input);
  const nextRead = deferred<ModelSettings>();
  const nextVersion = result.current.selectionVersion;
  const startingAgain = nextRead.promise.then(config => rerender({ chat: 0, source: 'A', settings: config, startRead: { selectionVersion: nextVersion } }));
  await act(async () => { nextRead.resolve({ ...settings, design_model: last }); await startingAgain; });
  expect(result.current.model).toEqual(last);
  expect(requests).toHaveLength(outcome === 'none' ? 0 : 1);
});

it.each([false, true])('시작 설정 읽기 실패는 마지막 서버 또는 로컬 선택으로 열고 다음 성공 읽기에는 권한을 넘긴다 (로컬 %s)', async pick => {
  const input: ChatModelInput = { chat: 7, source: 'A', settings, room: { model: first } };
  const { result, rerender, reply, requests } = setup(input);
  if (pick) {
    await act(async () => { result.current.selectModel(first); });
    await reply(0, first);
  }
  await result.current.waitForWrites();
  const selectionVersion = result.current.selectionVersion;
  const read = deferred<ModelSettings>();
  const moving = read.promise.catch(() => rerender({ chat: 0, source: 'A', settings, startRead: { selectionVersion, failed: true } }));
  await act(async () => { read.reject(new Error('설정 읽기 실패')); await moving; });
  expect(result.current.model).toEqual(pick ? first : last);
  rerender(input);
  rerender({ chat: 0, source: 'A', settings: { ...settings, design_model: last }, startRead: { selectionVersion } });
  expect(result.current.model).toEqual(last);
  expect(requests).toHaveLength(pick ? 1 : 0);
});

it('쓰기 완료 대기는 기다리는 도중 추가된 선택의 저장까지 포함한다', async () => {
  const { result, reply } = setup();
  await act(async () => { result.current.selectModel(first); });
  let completed = false;
  const waiting = result.current.waitForWrites().then(value => { completed = true; return value; });
  await act(async () => { result.current.selectEffort(0); });
  await reply(0, first);
  expect(completed).toBe(false);
  expect(result.current.saving).toBe(1);
  await reply(1, { ...first, effort: 'low' });
  expect(await waiting).toBe(true);
  expect(result.current.model?.effort).toBe('low');
});

it('미지원 조작은 쓰지 않고 unmount 뒤 응답·실패도 상태나 오류를 게시하지 않는다', async () => {
  const { result, rerender, unmount, requests, reply, api } = setup();
  act(() => { result.current.selectEffort(-1); });
  rerender({ chat: 0, source: 'A', settings: { ...settings, models: {} } });
  act(() => { result.current.selectEffort(0); result.current.toggleFast(); });
  expect(requests).toHaveLength(0);
  await act(async () => { result.current.selectModel(first); });
  const waiting = result.current.waitForWrites();
  unmount();
  await reply(0, first, 500);
  expect(await waiting).toBe(false);
  expect(api.errors.getSnapshot().notices).toHaveLength(0);
});
