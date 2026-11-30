import { useRef } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { ApiClient } from '../../data/api';
import { ConsoleDataProvider } from '../../data/context';
import { ConsoleStore } from '../../data/store';
import { applyLanguage } from '../../app/language';
import { ChatModelPicker, useChatModelState } from './index';
import type { ChatModelInput, ModelSettings } from './index';

const originalMedia = window.matchMedia;
const nativePopover = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'showPopover');
let touch = false;
const media = new Set<{ query: string; target: MediaQueryList }>();
beforeEach(() => {
  touch = false;
  window.innerWidth = 1200;
  // happy-dom has no native top-layer API. All DOM, focus and interaction are real
  // happy-dom/React Aria; only this browser primitive and the media input are supplied.
  Object.defineProperty(HTMLElement.prototype, 'showPopover', { configurable: true, value() {} });
  window.matchMedia = query => {
    if (!query.includes('pointer: coarse')) return originalMedia.call(window, query);
    const target = new EventTarget() as MediaQueryList;
    Object.defineProperties(target, { matches: { get: () => touch }, media: { value: query } });
    media.add({ query, target });
    return target;
  };
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
});
afterEach(() => {
  window.matchMedia = originalMedia;
  if (nativePopover) Object.defineProperty(HTMLElement.prototype, 'showPopover', nativePopover);
  else Reflect.deleteProperty(HTMLElement.prototype, 'showPopover');
  media.clear();
});
async function mode(width: number, coarse = false) {
  await act(async () => {
    touch = coarse;
    window.innerWidth = width;
    window.dispatchEvent(new Event('resize'));
    media.forEach(({ target }) => target.dispatchEvent(new Event('change')));
  });
}
const settings: ModelSettings = {
  roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high', context_tokens: 12000 }] },
  models: { codex: [
    { id: 'Alpha', reasoning_efforts: ['low'], service_tiers: [], context_tokens: 8000 },
    { id: 'Beta', reasoning_efforts: ['low', 'high'], service_tiers: [{ id: 'priority' }], context_tokens: 12000 },
    { id: 'Zeta', reasoning_efforts: ['low', 'high'] },
  ] },
};
const providers = [{ id: 'codex', name: 'OpenAI', connected: true }] as const;
const context = { context_model: 'codex/Beta', context_used: 6000, context_window: 12000, context_turn: 3 };
function Composer({ input, visible = true }: { input: ChatModelInput; visible?: boolean }) {
  const composeRef = useRef<HTMLDivElement>(null), inputRef = useRef<HTMLTextAreaElement>(null), conversationRef = useRef<HTMLDivElement>(null);
  const state = useChatModelState(input);
  return <div ref={conversationRef}>
    <div ref={composeRef} hidden={!visible}>
      <textarea ref={inputRef} aria-label="작성" defaultValue="미전송 초안" />
      <ChatModelPicker state={state} settings={input.settings!} providers={providers} context={context} usage="누적 사용량 · 입력 1.5k (캐시 500) · 출력 250"
        composeRef={composeRef} inputRef={inputRef} conversationRef={conversationRef} visible={visible} scope={`${input.source}/${input.chat}`} />
    </div><button>바깥</button>
  </div>;
}
function setup(overrides: Partial<ChatModelInput> = {}) {
  const requests: { path: string; init: RequestInit; resolve: (response: Response) => void }[] = [];
  const api = new ApiClient((path, init) => new Promise(resolve => { requests.push({ path, init, resolve }); }));
  const store = new ConsoleStore(api);
  const input: ChatModelInput = { chat: 7, source: '출처 A', settings, room: { model: settings.roles.reviewer[0] }, ...overrides };
  const tree = (value = input, visible = true) => <ConsoleDataProvider store={store}><Composer input={value} visible={visible} /></ConsoleDataProvider>;
  const mounted = render(tree());
  const reply = async (index: number, status = 200) => {
    const model = JSON.parse(String(requests[index].init.body)).model;
    await act(async () => requests[index].resolve(new Response(JSON.stringify({ model: { ...model, context_tokens: 9876 }, error: '저장 거절' }), { status })));
  };
  return { ...mounted, requests, input, reply, tree };
}
it.each([false, true])('Fast 지원 확인 %s에서 저장된 다른 tier를 보존해 표시하고 열기만으로 저장하지 않는다', async known => {
  const model = { ...settings.roles.reviewer[0], service_tier: 'flex' };
  const config: ModelSettings = known ? settings : { ...settings, models: { ...settings.models, status: { codex: { ok: false } } } };
  const { requests } = setup({ settings: config, room: { model } });
  await userEvent.setup().click(trigger());
  expect(screen.getByText(known ? '저장 선택 flex · Fast 아님' : '저장 선택 flex')).toBeTruthy();
  // Cumulative usage is read in the picker surface, under the context reading.
  expect(within(screen.getByRole('dialog', { name: '모델 선택' })).getByText('누적 사용량 · 입력 1.5k (캐시 500) · 출력 250')).toBeTruthy();
  expect(screen.queryByRole('button', { name: 'Fast: 추가 사용량이 생길 수 있습니다.' }) !== null).toBe(known);
  expect(requests).toHaveLength(0);
});

const trigger = () => screen.getByRole('button', { name: /^모델 codex\// });
const body = (request: { init: RequestInit }) => JSON.parse(String(request.init.body));
const candidate = (input: HTMLElement) => document.getElementById(input.getAttribute('aria-activedescendant') || '');
async function openList(user: ReturnType<typeof userEvent.setup>, pc = true) {
  await user.click(trigger());
  if (pc) await user.click(screen.getByRole('button', { name: 'Beta' }));
  return screen.getByRole('searchbox', { name: '모델 검색' }) as HTMLInputElement;
}

it('PC 조작은 출처별로 한 번 저장하고 강도·Fast는 표면·포커스를 유지하며 모델 확정은 닫는다', async () => {
  const user = userEvent.setup();
  const { requests, reply } = setup();
  await user.click(trigger());
  expect(document.activeElement).toBe(screen.getByRole('slider', { name: '추론 강도' }));
  const fast = screen.getByRole('button', { name: 'Fast: 추가 사용량이 생길 수 있습니다.' });
  await user.click(fast);
  await waitFor(() => expect(requests).toHaveLength(1));
  expect(requests[0].path).toBe('/design/model?project=%EC%B6%9C%EC%B2%98+A');
  expect(body(requests[0])).toEqual({ chat: 7, model: { provider: 'codex', model: 'Beta', effort: 'high', service_tier: 'priority', context_tokens: 0 } });
  expect(screen.getByRole('status', { name: '저장 중' })).toBeTruthy();
  await reply(0);
  expect(screen.queryByRole('status', { name: '저장 중' })).toBeNull();
  expect(document.activeElement).toBe(fast);
  expect(fast.getAttribute('aria-pressed')).toBe('true');
  act(() => screen.getByRole('slider').focus());
  await user.keyboard('{ArrowLeft}');
  await waitFor(() => expect(requests).toHaveLength(2));
  expect(body(requests[1]).model).toMatchObject({ model: 'Beta', effort: 'low', service_tier: 'priority', context_tokens: 0 });
  await reply(1);
  expect(document.activeElement).toBe(screen.getByRole('slider'));
  await user.click(screen.getByRole('button', { name: 'Beta' }));
  const search = screen.getByRole('searchbox');
  expect(document.activeElement).toBe(search);
  await user.type(search, 'Alpha');
  expect(requests).toHaveLength(2);
  await user.keyboard('{Home}{Enter}');
  await waitFor(() => expect(requests).toHaveLength(3));
  expect(body(requests[2]).model).toEqual({ provider: 'codex', model: 'Alpha', effort: 'low', service_tier: 'default', context_tokens: 0 });
  expect(screen.queryByRole('dialog', { name: '모델 선택' })).toBeNull();
  expect(document.activeElement).toBe(trigger());
  expect(screen.getByText('이 모델의 지원에 맞춰 다음 전송 설정을 기본값으로 바꿨습니다.')).toBeTruthy();
  await reply(2, 400);
  expect(screen.getByRole('alert').textContent).toBe('저장 거절');
  expect(trigger().getAttribute('aria-invalid')).toBe('true');
  expect(trigger().textContent).toBe('Alpha · low');
  await user.click(trigger());
  await user.click(screen.getByRole('button', { name: 'Alpha' }));
  await user.click(screen.getByRole('option', { name: 'codex / Alpha' }));
  await waitFor(() => expect(requests).toHaveLength(4));
  expect(screen.queryByRole('alert')).toBeNull();
  await reply(3);
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(document.activeElement).toBe(trigger());
});

it.each([{ kind: '좁은 정밀 포인터', chat: 7, source: '출처 A' }, { kind: '터치', chat: 0, source: '출처 B' }])(
  '$kind — 열기·모델 확정은 초안·선택 범위를 지키고 textarea를 다시 포커스하지 않는다', async ({ kind, chat, source }) => {
  await mode(390, kind === '터치');
  const user = userEvent.setup();
  const { requests, reply } = setup({ chat, source });
  const draft = screen.getByRole('textbox', { name: '작성' }) as HTMLTextAreaElement;
  draft.focus(); draft.setSelectionRange(1, 4, 'backward');
  const search = await openList(user, false);
  if (kind === '터치') expect(document.activeElement).not.toBe(search);
  else expect(document.activeElement).toBe(search);
  expect(draft.value).toBe('미전송 초안');
  expect([draft.selectionStart, draft.selectionEnd, draft.selectionDirection]).toEqual([1, 4, 'backward']);
  expect(requests).toHaveLength(0);
  expect(screen.getByText('6.0k / 12.0k')).toBeTruthy();
  expect(screen.getByText('마지막 완료 요청 · 턴 3 · codex/Beta')).toBeTruthy();
  await user.click(screen.getByRole('option', { name: 'codex / Alpha' }));
  await waitFor(() => expect(requests).toHaveLength(1));
  expect(body(requests[0])).toEqual({ chat, model: { provider: 'codex', model: 'Alpha', effort: 'low', service_tier: '', context_tokens: 0 } });
  expect(new URL(requests[0].path, 'http://console.local').searchParams.get('project')).toBe(source);
  expect(document.activeElement).toBe(trigger());
  await reply(0);
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(document.activeElement).not.toBe(draft);
});

it('목록 Esc는 모델명, 설정 Esc는 입력부 버튼으로 돌아가고 바깥 포커스는 빼앗지 않는다', async () => {
  const user = userEvent.setup();
  const { requests } = setup();
  const search = await openList(user);
  await user.type(search, 'Beta');
  await user.keyboard('{Escape}');
  expect(screen.queryByRole('searchbox')).toBeNull();
  expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Beta' }));
  expect((await screen.findByRole('tooltip')).textContent).toBe('Beta');
  await user.keyboard('{Escape}');
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(document.activeElement).toBe(trigger());
  await user.click(trigger());
  const outside = screen.getByRole('button', { name: '바깥' });
  act(() => outside.focus());
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(outside);
  expect(requests).toHaveLength(0);
});

function capabilitySettings(levels: readonly string[], failure?: 'status' | 'lookup'): ModelSettings {
  return { ...settings, models: {
    codex: [{ ...settings.models.codex![1], reasoning_efforts: levels, capability_lookup_failed: failure === 'lookup' }],
    status: failure === 'status' ? { codex: { ok: false } } : undefined,
  } };
}

it.each([
  { control: '추론', failure: 'status' as const },
  { control: 'Fast', failure: 'lookup' as const },
])('능력 $failure 갱신은 포커스된 $control 제거 뒤 보이는 모델명/검색으로 인계한다', async ({ control, failure }) => {
  const user = userEvent.setup();
  const { rerender, tree, input, requests } = setup();
  await user.click(trigger());
  const focused = control === '추론' ? screen.getByRole('slider') : screen.getByRole('button', { name: 'Fast: 추가 사용량이 생길 수 있습니다.' });
  act(() => focused.focus());
  rerender(tree({ ...input, settings: capabilitySettings([], failure) }));
  expect(focused.isConnected).toBe(false);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Beta' }));
  expect(screen.getByRole('dialog', { name: '모델 선택' })).toBeTruthy();
  expect(requests).toHaveLength(0);
  await user.keyboard('{Escape}');
  expect(document.activeElement).toBe(trigger());
});

it('비PC 능력 갱신은 검색으로 인계하고 이미 바깥으로 이동한 포커스를 가로채지 않는다', async () => {
  await mode(550);
  const user = userEvent.setup();
  const { rerender, tree, input, requests } = setup();
  const search = await openList(user, false);
  act(() => screen.getByRole('slider').focus());
  rerender(tree({ ...input, settings: capabilitySettings([], 'lookup') }));
  expect(document.activeElement).toBe(search);
  const outside = screen.getByRole('button', { name: '바깥' });
  act(() => outside.focus());
  rerender(tree({ ...input, settings: capabilitySettings(['low']) }));
  expect(document.activeElement).toBe(outside);
  expect(requests).toHaveLength(0);
});

it.each([
  { before: ['low', 'high'], after: ['low', 'medium', 'high'], replaced: true },
  { before: ['low', 'medium', 'high'], after: ['none', 'low', 'medium', 'high', 'xhigh', 'max'], replaced: true },
  { before: ['low', 'medium', 'high'], after: ['low', 'medium', 'high', 'max'], replaced: false },
])('추론 표현 교체 $before → $after 뒤 키 조작을 현재 제어에서 이어간다', async ({ before, after, replaced }) => {
  const user = userEvent.setup();
  const { rerender, tree, input, requests, reply } = setup({ settings: capabilitySettings(before) });
  await user.click(trigger());
  const previous = screen.getByRole('slider');
  expect(document.activeElement).toBe(previous);
  rerender(tree({ ...input, settings: capabilitySettings(after) }));
  const current = screen.getByRole('slider');
  expect(current === previous).toBe(!replaced);
  expect(document.activeElement).toBe(current);
  expect(requests).toHaveLength(0);
  await user.keyboard('{ArrowLeft}');
  await waitFor(() => expect(requests).toHaveLength(1));
  expect(body(requests[0]).model.effort).toBe('medium');
  await reply(0);
  expect(document.activeElement).toBe(current);
});

it('슬라이더 → 한 단계 버튼 → 미지원 전이도 포커스를 인계하며 읽기 갱신은 저장하지 않는다', async () => {
  const user = userEvent.setup();
  const { rerender, tree, input, requests } = setup();
  await user.click(trigger());
  rerender(tree({ ...input, settings: capabilitySettings(['low']) }));
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '추론 강도 · low' }));
  rerender(tree({ ...input, settings: capabilitySettings([]) }));
  expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Beta' }));
  expect(requests).toHaveLength(0);
});

it('SSE·모드·viewport 갱신은 검색·활성 후보·작성 DOM과 선택 범위를 보존한다', async () => {
  const user = userEvent.setup();
  const { rerender, tree, input, requests, reply } = setup();
  const draft = screen.getByRole('textbox', { name: '작성' }) as HTMLTextAreaElement;
  draft.setSelectionRange(1, 3, 'backward');
  const search = await openList(user);
  await user.type(search, 'codex');
  await user.keyboard('{End}');
  const active = candidate(search);
  const list = screen.getByRole('listbox');
  await user.click(screen.getByRole('button', { name: 'Fast: 추가 사용량이 생길 수 있습니다.' }));
  await waitFor(() => expect(requests).toHaveLength(1));
  await reply(0);
  act(() => search.focus());
  rerender(tree({ ...input, settings: { ...settings, models: { codex: [...settings.models.codex!, { id: 'Delta' }] } } }));
  await mode(550);
  await mode(550, true);
  fireEvent(window, new Event('resize'));
  await mode(1200);
  expect(screen.getByRole('searchbox')).toBe(search);
  expect(search.value).toBe('codex');
  expect(candidate(search)).toBe(active);
  expect(document.activeElement).toBe(search);
  expect(screen.getByRole('listbox')).toBe(list);
  expect(screen.getByRole('textbox', { name: '작성' })).toBe(draft);
  expect(draft.value).toBe('미전송 초안');
  expect([draft.selectionStart, draft.selectionEnd, draft.selectionDirection]).toEqual([1, 3, 'backward']);
  expect(requests).toHaveLength(1);
});

it.each([false, true])('textarea 복귀와 입력부 숨김은 포커스를 방해하지 않고 숨긴 뒤 재노출해도 닫혀 있다 (터치 %s)', async coarse => {
  await mode(390, coarse);
  const user = userEvent.setup();
  const { rerender, tree, requests } = setup();
  const draft = screen.getByRole('textbox', { name: '작성' });
  await openList(user, false);
  await user.click(draft);
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(document.activeElement).toBe(draft);
  const search = await openList(user, false);
  await user.click(search);
  const opener = trigger();
  let hiddenFocus = 0;
  opener.addEventListener('focus', () => { hiddenFocus++; });
  await act(async () => rerender(tree(undefined, false)));
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(document.activeElement).not.toBe(opener);
  expect(hiddenFocus).toBe(0);
  rerender(tree());
  let returningFocus = 0;
  trigger().addEventListener('focus', () => { returningFocus++; });
  await act(async () => new Promise<void>(resolve => requestAnimationFrame(() => resolve())));
  expect(hiddenFocus).toBe(0);
  expect(returningFocus).toBe(0);
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(requests).toHaveLength(0);
});
