import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { base, deferred } from '../../data/test-helpers';
import { useReload } from '../../header/ReloadBoundary';
import rolesSection from '../roles-models/settings';
import { initialSettings, language, mountSettings } from './test-helpers';

beforeEach(language);
afterEach(() => { vi.useRealTimers(); });
const box = (id: string) => within(document.getElementById(id)!);
async function choose(label: string, option: string) {
  const user = userEvent.setup({ delay: null });
  await user.click(screen.getByRole('button', { name: new RegExp(label) }));
  await user.click(await screen.findByRole('option', { name: option }));
}
function chooseSync(label: string, option: string) {
  const button = screen.getByRole('button', { name: new RegExp(label) });
  fireEvent.pointerDown(button);
  fireEvent.pointerUp(button);
  fireEvent.click(button);
  const item = screen.getByRole('option', { name: option });
  fireEvent.pointerDown(item);
  fireEvent.pointerUp(item);
  fireEvent.click(item);
}
const change = (node: HTMLElement, value: string) => fireEvent.change(node, { target: { value } });

it('autosaves valid judge mode bundles without save/cancel buttons, blocks incomplete edits with reasons, and keeps drafts across refresh', async () => {
  const f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  expect(box('judge').queryByRole('button', { name: '저장' })).toBeNull();
  expect(box('judge').queryByRole('button', { name: '취소' })).toBeNull();

  await choose('판정 방식', '로컬 서버');
  expect(box('judge').getByText('http:// 또는 https:// 서버 주소를 입력하세요.')).toBeTruthy();
  expect(box('judge').getByText('모델 이름을 입력하세요.')).toBeTruthy();
  const model = box('judge').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(model, 'draft-model'); model.focus();
  const held = deferred<Response>(); f.state.read = held.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  f.state.data = { ...f.state.data, judge: { ...f.state.data.judge, enabled: false } };
  await act(async () => held.resolve(Response.json(f.state.data)));
  f.state.read = null;
  expect(model.value).toBe('draft-model'); expect(document.activeElement).toBe(model);
  expect(box('judge').getByText('꺼짐')).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(0);

  // Completing the valid local bundle never posts while typing (even after 1s), and writes once on Enter/blur.
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  change(box('judge').getByRole('textbox', { name: '서버 주소' }), 'http://localhost:8000');
  change(model, 'accepted');
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(0);
  vi.useRealTimers();
  fireEvent.blur(model);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(1));
  expect(f.calls.find(call => call.path === '/judge/settings')?.body).toMatchObject({
    mode: 'local', url: 'http://localhost:8000', model: 'accepted', revision: 'r0',
  });
  expect(model.value).toBe('accepted');
  f.unmount();
  mountSettings('/settings/accounts', { data: f.state.data });
  expect((await screen.findByRole('textbox', { name: '모델 이름' }) as HTMLInputElement).value).toBe('accepted');
});

it('reverts failed judge and retrieval saves to the saved mode and retries the failed bundle', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  f.state.status = 500;
  await choose('판정 방식', 'Google Decision');
  await box('judge').findByText('save refused');
  expect(box('judge').getByRole('button', { name: /Jev \(TypeSafe\).*판정 방식/ })).toBeTruthy();
  expect(box('judge').getByRole('button', { name: '다시 시도' })).toBeTruthy();
  f.state.status = 200;
  await user.click(box('judge').getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(box('judge').queryByText('save refused')).toBeNull());
  expect(box('judge').getByRole('button', { name: /Google Decision.*판정 방식/ })).toBeTruthy();

  f.state.status = 500;
  await choose('검색 방식', 'embedding');
  await box('retrieval').findByText('save refused');
  expect(box('retrieval').queryByRole('textbox', { name: '모델 이름' })).toBeNull();
  f.state.status = 200;
  await user.click(box('retrieval').getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(box('retrieval').queryByText('save refused')).toBeNull());
  expect(box('retrieval').getByRole('textbox', { name: '모델 이름' })).toBeTruthy();
});

it('resets config drafts on a real revision conflict and does not retry the rejected queue', async () => {
  const f = mountSettings('/settings/accounts', { data: { ...initialSettings(), retrieval: { method: 'decision', provider: 'local', model: 'gemini-embedding-001', url: '' } } });
  await screen.findByText('판정을 쓰지 않는 기능');
  await choose('검색 방식', 'embedding');
  change(box('retrieval').getByRole('textbox', { name: '모델 이름' }), 'draft-ret');
  f.state.data = { ...f.state.data, revision: 'r9' };
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2));
  const url = box('retrieval').getByRole('textbox', { name: '서버 주소' });
  change(url, 'http://localhost:11434');
  fireEvent.blur(url);
  await screen.findByText('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다');
  expect(f.calls.find(call => call.path === '/retrieval/save')?.body.revision).toBe('r0');
  expect(box('retrieval').queryByRole('textbox', { name: '모델 이름' })).toBeNull();
  expect(screen.queryByRole('button', { name: '다시 시도' })).toBeNull();
});

it.each(['judge', 'retrieval'] as const)('keeps newer %s form edits through an older successful save', async kind => {
  const f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  if (kind === 'judge') {
    await choose('판정 방식', '로컬 서버');
    change(box('judge').getByRole('textbox', { name: '서버 주소' }), 'http://localhost:8000');
  } else {
    await choose('검색 방식', 'embedding');
    await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1));
    f.calls.length = 0;
  }
  const held = deferred<Response>(); f.state.post = held.promise;
  const field = box(kind).getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(field, 'first');
  fireEvent.blur(field);
  await waitFor(() => expect(f.calls.some(call => call.path === (kind === 'judge' ? '/judge/settings' : '/retrieval/save'))).toBe(true));
  change(field, 'newer');
  const observed = kind === 'judge'
    ? { judge: { ...f.state.data.judge, mode: 'local', url: 'http://localhost:8000', model: 'first' } }
    : { retrieval: { method: 'embedding', provider: 'gemini', model: 'first' } };
  const prevRev = kind === 'judge' ? 'r0' : 'r0x';
  await act(async () => held.resolve(Response.json({ previous_revision: prevRev, revision: 'r1', ...observed })));
  expect(box(kind).getByRole('textbox', { name: '모델 이름' })).toBe(field);
  expect(field.value).toBe('newer');
});

it.each(['judge', 'retrieval'] as const)('keeps newer %s edits when the older save conflicts', async kind => {
  const f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  if (kind === 'judge') {
    await choose('판정 방식', '로컬 서버');
    change(box('judge').getByRole('textbox', { name: '서버 주소' }), 'http://localhost:8000');
  } else {
    await choose('검색 방식', 'embedding');
    await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1));
    f.calls.length = 0;
  }
  const reads = f.calls.filter(call => call.path === '/api/settings').length;
  const held = deferred<Response>(); f.state.post = held.promise;
  const field = box(kind).getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(field, 'first');
  fireEvent.blur(field);
  await waitFor(() => expect(f.calls.some(call => call.method === 'POST')).toBe(true));
  change(field, 'newer');
  await act(async () => held.resolve(Response.json({ error: 'external edit' }, { status: 409 })));
  expect(field.value).toBe('newer');
  expect(box(kind).getByRole('button', { name: '새로고침' })).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(reads);
});

it('filters chat judge models to connected non-CLI accounts and requires a model selection before saving', async () => {
  const f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  expect(f.calls.some(call => call.path === '/api/settings/models')).toBe(false);
  await choose('판정 방식', '채팅 모델');
  await screen.findByText('연결된 계정의 모델만 고를 수 있습니다.');
  expect(box('judge').getByText('채팅 모델을 선택하세요.')).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(0);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: /^모델 선택 채팅 모델$/ }));
  expect(await screen.findByRole('option', { name: 'sol' })).toBeTruthy();
  expect(screen.queryByRole('option', { name: 'cli' })).toBeNull();
  expect(screen.queryByRole('option', { name: 'hidden' })).toBeNull();
  await user.click(screen.getByRole('option', { name: 'sol' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(1));
  expect(f.calls.find(call => call.path === '/judge/settings')?.body).toMatchObject({ mode: 'chat', provider: 'codex', model: 'sol' });
});

it('saves keys on Enter or blur without save/cancel buttons, clears and offers retry on failure, keeps newer edits, and confirms deletion', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  const key = await screen.findByLabelText('Google API 키') as HTMLInputElement;
  expect(key.type).toBe('password'); expect(key.autocomplete).toBe('off');
  const area = within(key.closest('.settings-stack')!);
  expect(area.queryByRole('button', { name: '저장' })).toBeNull();
  expect(area.queryByRole('button', { name: '취소' })).toBeNull();

  // Typing alone does not post; Enter posts once, failure clears input with retry, and retry succeeds.
  change(key, 'bad');
  expect(f.calls.filter(call => call.path === '/judge/key')).toHaveLength(0);
  f.state.status = 400;
  fireEvent.keyDown(key, { key: 'Enter' });
  await area.findByText('save refused');
  expect(key.value).toBe(''); expect(key.getAttribute('aria-invalid')).toBe('true');
  expect(area.getByText(/키 없음/)).toBeTruthy();
  f.state.status = 200;
  await user.click(area.getByRole('button', { name: '다시 시도' }));
  await area.findByText(/키 있음/);
  expect(f.calls.filter(call => call.path === '/judge/key')).toHaveLength(2);
  expect(f.calls.filter(call => call.path === '/judge/key')[1].body).toEqual({ service: 'google', key: 'bad' });

  // Blur also saves once and preserves newer edits typed during an in-flight request.
  const held = deferred<Response>(); f.state.post = held.promise;
  change(key, 'first');
  fireEvent.blur(key);
  change(key, 'newer');
  await act(async () => held.resolve(Response.json({})));
  f.state.post = null;
  await area.findByText(/키 있음/);
  expect(key.value).toBe('newer');
  await user.click(area.getByRole('button', { name: '키 삭제' }));
  const dialog = await screen.findByRole('dialog');
  await user.click(within(dialog).getByRole('button', { name: '삭제' }));
  await area.findByText(/키 없음/);
  expect(key.value).toBe('newer');
});

it('confirms cap increases and unlimited costs on commit, rejects invalid cap without retry, and reverts failed cap saves', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  const cap = await screen.findByRole('spinbutton', { name: '월 상한 (USD)' }) as HTMLInputElement;
  change(cap, '-1');
  fireEvent.blur(cap);
  expect(cap.value).toBe('-1');
  expect(screen.getByText('월 상한은 0 이상의 유한한 금액이어야 합니다.')).toBeTruthy();
  expect(screen.queryByRole('button', { name: '다시 시도' })).toBeNull();

  // Typing a valid cap never posts or opens confirmation before blur/Enter.
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  change(cap, '10');
  act(() => { vi.advanceTimersByTime(1000); });
  expect(screen.queryByRole('dialog', { name: '월 상한 변경' })).toBeNull();
  expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(0);
  vi.useRealTimers();

  fireEvent.keyDown(cap, { key: 'Enter' });
  let dialog = await screen.findByRole('dialog', { name: '월 상한 변경' });
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(0);
  change(cap, '0');
  fireEvent.blur(cap);
  dialog = await screen.findByRole('dialog', { name: '월 상한 변경' });
  expect(dialog.textContent).toContain('무제한');
  await user.click(within(dialog).getByRole('button', { name: '월 상한 변경' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(1));
  change(cap, '4');
  fireEvent.blur(cap);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(2));
  expect(screen.queryByRole('dialog', { name: '월 상한 변경' })).toBeNull();

  // Failed cap write reverts to saved 4 and succeeds on retry.
  f.state.status = 500;
  change(cap, '3');
  fireEvent.blur(cap);
  await box('judge').findByText('save refused');
  expect(cap.value).toBe('4');
  f.state.status = 200;
  await user.click(box('judge').getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(box('judge').queryByText('save refused')).toBeNull());
  expect(cap.value).toBe('3');
});

it.each([2, 0])('confirms queued cap %s against the preceding completed decrease', async next => {
  const f = mountSettings('/settings/accounts'), user = userEvent.setup();
  const cap = await screen.findByRole('spinbutton', { name: '월 상한 (USD)' });
  const held = deferred<Response>(); f.state.post = held.promise;
  change(cap, '1');
  fireEvent.blur(cap);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(1));
  change(cap, String(next));
  fireEvent.blur(cap);
  f.state.post = null;
  f.state.data = { ...f.state.data, revision: 'r1', judge: { ...f.state.data.judge, monthly_usd_cap: 1 } };
  await act(async () => held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1', judge: f.state.data.judge })));
  const dialog = await screen.findByRole('dialog', { name: '월 상한 변경' });
  expect(dialog.textContent).toContain('$1');
  expect(dialog.textContent).toContain(next === 0 ? '무제한' : '$2');
  expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(1);
  await user.click(within(dialog).getByRole('button', { name: '월 상한 변경' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/judge/cap')[1].body).toMatchObject({ monthly_usd_cap: next, revision: 'r1' });
});

it('recovers only the conflicted field and retains keys and unrelated forms even when recovery fails', async () => {
  const f = mountSettings('/settings/accounts', { data: { ...initialSettings(), retrieval: { method: 'decision', provider: 'local', model: 'gemini-embedding-001', url: '' } } }), user = userEvent.setup();
  const key = await screen.findByLabelText('Google API 키') as HTMLInputElement;
  change(key, 'keep-secret');
  await choose('검색 방식', 'embedding');
  const model = box('retrieval').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(model, 'keep-model');
  await user.click(screen.getByRole('link', { name: '실행 설정', hidden: true }));
  const time = await screen.findByRole('spinbutton', { name: '최대 병렬작업 허용 설정값' }) as HTMLInputElement;
  f.state.read = Promise.resolve(Response.json({ error: 'recovery failed' }, { status: 500 }));
  f.state.status = 409; change(time, '4'); fireEvent.blur(time);
  await box('limits-section').findByText('save refused');
  f.state.status = 200; f.state.read = Promise.resolve(Response.json({ error: 'recovery failed' }, { status: 500 }));
  await user.click(box('limits-section').getByRole('button', { name: '새로고침' }));
  await screen.findByText(/recovery failed/);
  expect(time.value).toBe('4');
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect(screen.getByLabelText('Google API 키')).toBe(key); expect(key.value).toBe('keep-secret');
  expect(model.value).toBe('keep-model');
  await user.click(screen.getByRole('link', { name: '실행 설정', hidden: true }));
  f.state.read = null; f.state.data.revision = 'r9';
  await user.click(box('limits-section').getByRole('button', { name: '새로고침' }));
  await waitFor(() => expect(time.value).toBe(String(initialSettings().limits?.max_parallel_tasks)));
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect(key.value).toBe('keep-secret'); expect(model.value).toBe('keep-model');
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
});

it('keeps incomplete retrieval edits across tabs without posting and saves once when committed valid', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts', { data: { ...initialSettings(), retrieval: { method: 'decision', provider: 'local', model: 'gemini-embedding-001', url: '' } } });
  await screen.findByText('판정을 쓰지 않는 기능');
  expect(box('retrieval').queryByRole('button', { name: '저장' })).toBeNull();
  expect(box('retrieval').queryByRole('button', { name: '취소' })).toBeNull();
  await choose('검색 방식', 'embedding');
  change(box('retrieval').getByRole('textbox', { name: '모델 이름' }), ' embedding-model ');
  expect(box('retrieval').getByText('http:// 또는 https:// 서버 주소를 입력하세요.')).toBeTruthy();
  await user.click(screen.getByRole('link', { name: '실행 설정', hidden: true }));
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect((box('retrieval').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement).value).toBe(' embedding-model ');
  expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(0);
  const url = box('retrieval').getByRole('textbox', { name: '서버 주소' });
  change(url, ' http://localhost:11434 ');
  fireEvent.blur(url);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1));
  expect(f.calls.find(call => call.path === '/retrieval/save')?.body).toEqual({
    method: 'embedding', provider: 'local', url: 'http://localhost:11434', model: 'embedding-model', revision: 'r0',
  });
});

it('shares one models read across RolesModels and ChatModel, ignores unchanged login/base, and updates both on refresh or provider change', async () => {
  const user = userEvent.setup();
  const providers = [
    { id: 'codex', name: 'Codex', connected: true },
    { id: 'claude', name: 'Claude', connected: false },
    { id: 'agy', name: 'Antigravity CLI', connected: true, cli: true },
  ];
  const f = mountSettings('/settings/accounts', { sections: [rolesSection], providers });
  const modelCalls = () => f.calls.filter(call => call.path === '/api/settings/models').length;
  const settingsCalls = () => f.calls.filter(call => call.path === '/api/settings').length;
  await screen.findByText('판정을 쓰지 않는 기능');
  expect(modelCalls()).toBe(0);

  await choose('판정 방식', '채팅 모델');
  await screen.findByText('연결된 계정의 모델만 고를 수 있습니다.');
  expect(modelCalls()).toBe(1);

  await user.click(screen.getByRole('link', { name: 'Role·모델', hidden: true }));
  await screen.findByRole('heading', { name: '역할별 모델' });
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(screen.getByRole('button', { name: '쓰는 모델만' }));
  expect(screen.getByRole('checkbox', { name: 'codex:sol' })).toBeTruthy();
  expect(modelCalls()).toBe(1);

  // Leaving settings and returning to both tabs keeps the single read.
  await user.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ }));
  await screen.findByRole('heading', { name: 'Tasks' });
  await act(async () => { window.history.back(); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: '역할별 모델' });
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  await screen.findByText('연결된 계정의 모델만 고를 수 있습니다.');
  expect(modelCalls()).toBe(1);

  // Unchanged connected provider set on login and base must not refetch models.
  const beforeUnchanged = settingsCalls();
  f.state.data = { ...f.state.data, revision: 'r1', accounts: [...f.state.data.accounts!, { provider: 'codex', connected: true }] };
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(settingsCalls()).toBe(beforeUnchanged + 1));
  expect(modelCalls()).toBe(1);

  const seed = base('A');
  seed.sources[0].snapshot = { ...seed.sources[0].snapshot, providers };
  act(() => f.store.base(seed));
  await waitFor(() => expect(settingsCalls()).toBe(beforeUnchanged + 2));
  expect(modelCalls()).toBe(1);

  // Manual "새 모델 갱신" fetches once and updates both RolesModels and ChatModel.
  f.state.models = { ...f.state.models, codex: [{ id: 'sol' }, { id: 'sol-2' }], status: { codex: { ok: true } } };
  await user.click(screen.getByRole('link', { name: 'Role·모델', hidden: true }));
  await user.click(screen.getByRole('button', { name: '새 모델 갱신' }));
  await screen.findByRole('checkbox', { name: 'codex:sol-2' });
  expect(modelCalls()).toBe(2);
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  await user.click(screen.getByRole('button', { name: /^모델 선택 채팅 모델$/ }));
  expect(await screen.findByRole('option', { name: 'sol-2' })).toBeTruthy();
  await user.keyboard('{Escape}');
  expect(modelCalls()).toBe(2);

  // Connecting a new provider triggers one reload and updates both surfaces.
  const nextProviders = providers.map(provider => provider.id === 'claude' ? { ...provider, connected: true } : provider);
  f.state.data = { ...f.state.data, revision: 'r2', accounts: [...f.state.data.accounts!, { provider: 'claude', connected: true }] };
  f.state.models = { ...f.state.models, claude: [{ id: 'opus-next' }], status: { codex: { ok: true }, claude: { ok: true } } };
  act(() => {
    f.store.rows({ source: 'A', providers: nextProviders });
    f.store.tables({ project: 'A', tables: ['login'] });
  });
  await waitFor(() => expect(modelCalls()).toBe(3));
  await user.click(screen.getByRole('button', { name: /^모델 선택 채팅 모델$/ }));
  expect(await screen.findByRole('option', { name: 'opus-next' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await user.click(screen.getByRole('link', { name: 'Role·모델', hidden: true }));
  await screen.findByRole('checkbox', { name: 'claude:opus-next' });
  expect(modelCalls()).toBe(3);
});

it('shares a models failure across ChatModel and RolesModels without auto-retrying and recovers both on retry', async () => {
  const user = userEvent.setup();
  const providers = [{ id: 'codex', name: 'Codex', connected: true }];
  const f = mountSettings('/settings/accounts', { sections: [rolesSection], providers });
  const modelCalls = () => f.calls.filter(call => call.path === '/api/settings/models').length;
  f.state.modelsRead = Promise.resolve(Response.json({ error: 'catalog unavailable' }, { status: 500 }));
  await screen.findByText('판정을 쓰지 않는 기능');
  await choose('판정 방식', '채팅 모델');
  await box('judge').findByText(/catalog unavailable/);
  expect(modelCalls()).toBe(1);

  await user.click(screen.getByRole('link', { name: 'Role·모델', hidden: true }));
  await screen.findByRole('heading', { name: '역할별 모델' });
  const rolesArea = within(document.querySelector<HTMLElement>('.roles-models')!);
  expect(rolesArea.getByText(/catalog unavailable/)).toBeTruthy();
  expect(modelCalls()).toBe(1);

  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect(modelCalls()).toBe(1);

  f.state.modelsRead = null;
  await user.click(box('judge').getByRole('button', { name: '다시 시도' }));
  await screen.findByText('연결된 계정의 모델만 고를 수 있습니다.');
  expect(modelCalls()).toBe(2);
  await user.click(screen.getByRole('button', { name: /^모델 선택 채팅 모델$/ }));
  expect(await screen.findByRole('option', { name: 'sol' })).toBeTruthy();
  await user.keyboard('{Escape}');

  await user.click(screen.getByRole('link', { name: 'Role·모델', hidden: true }));
  expect(rolesArea.queryByText(/catalog unavailable/)).toBeNull();
  await user.click(rolesArea.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(rolesArea.getByRole('button', { name: '쓰는 모델만' }));
  expect(rolesArea.getByRole('checkbox', { name: 'codex:sol' })).toBeTruthy();
  expect(modelCalls()).toBe(2);
});

it('gives Google API key its own section heading and opens accounts tab for /settings/none with late model preservation', async () => {
  const held = deferred<Response>();
  const f = mountSettings('/settings/none');
  f.state.modelsRead = held.promise;
  await screen.findByRole('heading', { name: '판정' });
  expect(screen.getByRole('heading', { name: 'Google API 키' }).closest('section')?.id).toBe('google-key');
  expect(screen.getByRole('link', { name: 'Provider 계정', hidden: true }).getAttribute('aria-current')).toBe('page');

  await choose('판정 방식', '채팅 모델');
  expect(box('judge').getByText('목록 받는 중…')).toBeTruthy();
  const trigger = screen.getByRole('button', { name: /^모델 선택 채팅 모델$/ });
  trigger.focus();
  await act(async () => held.resolve(Response.json(f.state.models)));
  f.state.modelsRead = null;
  await screen.findByText('연결된 계정의 모델만 고를 수 있습니다.');
  expect(document.activeElement).toBe(trigger);
  await userEvent.setup().click(trigger);
  expect(await screen.findByRole('option', { name: 'sol' })).toBeTruthy();
});

it('confirms subsequent cap increases against the reloaded baseline after a 409 conflict', async () => {
  const f = mountSettings('/settings/accounts'), user = userEvent.setup();
  const cap = await screen.findByRole('spinbutton', { name: '월 상한 (USD)' }) as HTMLInputElement;
  expect(cap.value).toBe('5');

  // Decrease to 3 triggers a 409 conflict; server has moved the cap to $8 on revision r9.
  f.state.status = 409;
  f.state.data = { ...f.state.data, revision: 'r9', judge: { ...f.state.data.judge, monthly_usd_cap: 8 } };
  change(cap, '3');
  fireEvent.blur(cap);
  await waitFor(() => expect(cap.value).toBe('8'));

  // Increasing from the reloaded $8 to $12 must confirm with the new $8 baseline (not the old $5).
  f.state.status = 200;
  change(cap, '12');
  fireEvent.blur(cap);
  const dialog = await screen.findByRole('dialog', { name: '월 상한 변경' });
  expect(dialog.textContent).toContain('$8');
  expect(dialog.textContent).toContain('$12');
  expect(dialog.textContent).not.toContain('$5');
  await user.click(within(dialog).getByRole('button', { name: '월 상한 변경' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/judge/cap')[1].body).toMatchObject({ monthly_usd_cap: 12, revision: 'r9' });
});

it('saves choosing controls immediately without timers, commits text on Enter/blur with trailing-space preservation, and keeps JudgeSection status clean while invalid', async () => {
  function ReloadTrigger() {
    const reload = useReload();
    return <button onClick={() => { void reload.leave({ language: 'en' }); }}>switch language</button>;
  }
  const user = userEvent.setup();
  const f = mountSettings('/settings/accounts', { sections: [{ id: 'reload', tab: 'accounts', order: 99, Component: ReloadTrigger }] });
  await screen.findByText('판정을 쓰지 않는 기능');
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  // Switching to incomplete chat mode must not alter saved JudgeSection status ("키 없음", not "계정 없음").
  chooseSync('판정 방식', '채팅 모델');
  expect(document.querySelector('#judge > p[role="status"]')?.textContent).toBe('키 없음');
  expect(box('judge').queryByText('계정 없음')).toBeNull();
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(0);

  // Choosing Google Decision saves immediately with zero timer advancement.
  chooseSync('판정 방식', 'Google Decision');
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(1);
  await act(async () => { await Promise.resolve(); });

  // Typing local judge fields with trailing space never posts while focused, even after 1s; Enter saves once while preserving trailing space.
  chooseSync('판정 방식', '로컬 서버');
  change(box('judge').getByRole('textbox', { name: '서버 주소' }), 'http://localhost:8000');
  const judgeModel = box('judge').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(judgeModel, 'llama');
  change(judgeModel, 'llama ');
  expect(judgeModel.value).toBe('llama ');
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(1);
  fireEvent.keyDown(judgeModel, { key: 'Enter' });
  await act(async () => { await Promise.resolve(); });
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(2);
  expect(f.calls.filter(call => call.path === '/judge/settings')[1].body).toMatchObject({ mode: 'local', url: 'http://localhost:8000', model: 'llama' });
  expect(judgeModel.value).toBe('llama ');

  // Trailing space left after Enter trim save stays while focused, never marks dirty, does not re-post, and normalizes on blur.
  vi.useRealTimers();
  await user.click(screen.getByRole('button', { name: 'switch language' }));
  await waitFor(() => expect(f.calls.some(call => call.path === '/settings/language')).toBe(true));
  expect(screen.queryByRole('dialog', { name: '언어 변경' })).toBeNull();
  fireEvent.blur(judgeModel);
  expect(judgeModel.value).toBe('llama');
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(2);

  // Choosing embedding saves immediately without timer; editing retrieval model waits for Enter/blur.
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  chooseSync('검색 방식', 'embedding');
  expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1);
  await act(async () => { await Promise.resolve(); });
  const retModel = box('retrieval').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(retModel, 'nomic');
  change(retModel, 'nomic ');
  expect(retModel.value).toBe('nomic ');
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1);
  fireEvent.keyDown(retModel, { key: 'Enter' });
  await act(async () => { await Promise.resolve(); });
  expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(2);
  expect(f.calls.filter(call => call.path === '/retrieval/save')[1].body).toMatchObject({ method: 'embedding', provider: 'gemini', model: 'nomic' });
  expect(retModel.value).toBe('nomic ');
  fireEvent.blur(retModel);
  expect(retModel.value).toBe('nomic');
  expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(2);
});

it('queues reverting back to the prior saved mode when a judge or retrieval save is already in flight', async () => {
  const f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');

  // Start saving Google Decision; while in flight, pass through invalid local and revert to saved Jev.
  const judgeHeld = deferred<Response>(); f.state.post = judgeHeld.promise;
  await choose('판정 방식', 'Google Decision');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(1));
  await choose('판정 방식', '로컬 서버');
  await choose('판정 방식', 'Jev (TypeSafe)');
  f.state.post = null;
  f.state.data = { ...f.state.data, revision: 'r1', judge: { ...f.state.data.judge, mode: 'google' } };
  await act(async () => judgeHeld.resolve(Response.json({
    previous_revision: 'r0', revision: 'r1', snapshot_revision: 'r1', judge: f.state.data.judge,
  })));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/judge/settings')[1].body).toMatchObject({ mode: 'jev', revision: 'r1' });
  expect(box('judge').getByRole('button', { name: /Jev \(TypeSafe\).*판정 방식/ })).toBeTruthy();

  // Same in-flight revert for retrieval (decision -> embedding in flight -> revert back to decision).
  const retHeld = deferred<Response>(); f.state.post = retHeld.promise;
  await choose('검색 방식', 'embedding');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1));
  await choose('검색 방식', '판정기');
  f.state.post = null;
  f.state.data = { ...f.state.data, revision: 'r2', retrieval: { method: 'embedding', provider: 'gemini', model: 'gemini-embedding-001' } };
  await act(async () => retHeld.resolve(Response.json({
    previous_revision: 'r1x', revision: 'r2', snapshot_revision: 'r2', retrieval: f.state.data.retrieval,
  })));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/retrieval/save')[1].body).toMatchObject({ method: 'decision', revision: 'r2' });
  expect(box('retrieval').queryByRole('textbox', { name: '모델 이름' })).toBeNull();
});

it('queues a newer judge key commit while an earlier key check is in flight and leaves no dirty draft when cleared to empty', async () => {
  function ReloadTrigger() {
    const reload = useReload();
    return <button onClick={() => { void reload.leave({ language: 'en' }); }}>switch language</button>;
  }
  const user = userEvent.setup();
  const f = mountSettings('/settings/accounts', { sections: [{ id: 'reload', tab: 'accounts', order: 99, Component: ReloadTrigger }] });
  const key = await screen.findByLabelText('Google API 키') as HTMLInputElement;
  const area = within(key.closest('.settings-stack')!);

  // Commit 'bad-key', then while check is in flight type 'good-key' and press Enter.
  const held = deferred<Response>(); f.state.post = held.promise;
  change(key, 'bad-key');
  fireEvent.keyDown(key, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/key')).toHaveLength(1));
  change(key, 'good-key');
  fireEvent.keyDown(key, { key: 'Enter' });
  f.state.post = null;
  await act(async () => held.resolve(Response.json({ error: 'bad key' }, { status: 400 })));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/key')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/judge/key')[1].body).toEqual({ service: 'google', key: 'good-key' });
  await area.findByText(/키 있음/);
  expect(key.value).toBe('');

  // Typing then erasing back to empty leaves no dirty draft for reload confirmation.
  change(key, 'x');
  change(key, '');
  fireEvent.blur(key);
  await user.click(screen.getByRole('button', { name: 'switch language' }));
  await waitFor(() => expect(f.calls.some(call => call.path === '/settings/language')).toBe(true));
  expect(screen.queryByRole('dialog', { name: '언어 변경' })).toBeNull();

  // Clearing and re-entering a key during an in-flight save or retry must not be wiped by the earlier generation.
  const firstInFlight = deferred<Response>(); f.state.post = firstInFlight.promise;
  change(key, 'key-1');
  fireEvent.keyDown(key, { key: 'Enter' });
  change(key, '');
  change(key, 'key-2');
  f.state.post = null;
  await act(async () => firstInFlight.resolve(Response.json({})));
  expect(key.value).toBe('key-2');

  // Failed save -> retry in flight -> new key typed must survive retry success.
  f.state.status = 500;
  fireEvent.keyDown(key, { key: 'Enter' });
  await area.findByText('save refused');
  expect(key.value).toBe('');
  const retryHeld = deferred<Response>(); f.state.post = retryHeld.promise; f.state.status = 200;
  await user.click(area.getByRole('button', { name: '다시 시도' }));
  change(key, 'key-3');
  f.state.post = null;
  await act(async () => retryHeld.resolve(Response.json({})));
  await waitFor(() => expect(area.queryByText('save refused')).toBeNull());
  expect(key.value).toBe('key-3');

  // Re-committing the identical in-flight key after clearing still clears input + dirty on 200 and reverts on 500 without duplicate POST.
  const sameOk = deferred<Response>(); f.state.post = sameOk.promise;
  const beforeSameOk = f.calls.filter(call => call.path === '/judge/key').length;
  change(key, 'sk-ok');
  fireEvent.keyDown(key, { key: 'Enter' });
  change(key, '');
  change(key, 'sk-ok');
  fireEvent.blur(key);
  expect(f.calls.filter(call => call.path === '/judge/key')).toHaveLength(beforeSameOk + 1);
  f.state.post = null;
  await act(async () => sameOk.resolve(Response.json({})));
  expect(key.value).toBe('');
  const beforeLang = f.calls.filter(call => call.path === '/settings/language').length;
  await user.click(screen.getByRole('button', { name: 'switch language' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/language')).toHaveLength(beforeLang + 1));
  expect(screen.queryByRole('dialog', { name: '언어 변경' })).toBeNull();

  const sameFail = deferred<Response>(); f.state.post = sameFail.promise;
  change(key, 'sk-fail');
  fireEvent.keyDown(key, { key: 'Enter' });
  change(key, '');
  change(key, 'sk-fail');
  fireEvent.blur(key);
  f.state.post = null;
  await act(async () => sameFail.resolve(Response.json({ error: 'key rejected' }, { status: 500 })));
  await area.findByText('key rejected');
  expect(key.value).toBe('');
});
