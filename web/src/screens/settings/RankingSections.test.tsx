import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { language, mountSettings } from './test-helpers';

beforeEach(language);
const box = (id: string) => within(document.getElementById(id)!);
async function choose(label: string, option: string) {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: new RegExp(label) }));
  await user.click(await screen.findByRole('option', { name: option }));
}
const change = (node: HTMLElement, value: string) => fireEvent.change(node, { target: { value } });

it('saves explicit judge settings only on Save, keeps edits during refresh, and Cancel restores the snapshot', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  await choose('판정 방식', '로컬 서버');
  const model = screen.getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(model, 'draft-model'); model.focus();
  const held = deferred<Response>(); f.state.read = held.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  f.state.data = { ...f.state.data, judge: { ...f.state.data.judge, enabled: false }, revision: 'r9' };
  await act(async () => held.resolve(Response.json(f.state.data)));
  f.state.read = null;
  expect(model.value).toBe('draft-model'); expect(document.activeElement).toBe(model);
  expect(box('judge').getByText('꺼짐')).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(0);
  await user.click(box('judge').getAllByRole('button', { name: '취소' })[0]);
  expect(screen.queryByRole('textbox', { name: '모델 이름' })).toBeNull();
  await choose('판정 방식', '로컬 서버');
  change(screen.getByRole('textbox', { name: '모델 이름' }), 'accepted');
  await user.click(box('judge').getAllByRole('button', { name: '저장' })[0]);
  await waitFor(() => expect(f.calls.find(call => call.path === '/judge/settings')?.body).toMatchObject({ mode: 'local', model: 'accepted', revision: 'r9' }));
  // The response must replace only the submitted generation, not newer input.
  expect((screen.getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement).value).toBe('accepted');
});

it('resets config drafts on a real revision conflict and does not retry the rejected queue', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  await choose('검색 방식', 'embedding');
  change(box('retrieval').getByRole('textbox', { name: '모델 이름' }), 'draft-ret');
  f.state.data = { ...f.state.data, revision: 'r9' };
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2));
  await user.click(box('retrieval').getByRole('button', { name: '저장' }));
  await screen.findByText('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다');
  expect(f.calls.find(call => call.path === '/retrieval/save')?.body.revision).toBe('r0');
  expect(box('retrieval').queryByRole('textbox', { name: '모델 이름' })).toBeNull();
  expect(screen.queryByRole('button', { name: '다시 시도' })).toBeNull();
});

it.each(['judge', 'retrieval'] as const)('keeps newer %s form edits through an older successful save', async kind => {
  const f = mountSettings('/settings/accounts'), user = userEvent.setup();
  await screen.findByText('판정을 쓰지 않는 기능');
  await choose(kind === 'judge' ? '판정 방식' : '검색 방식', kind === 'judge' ? '로컬 서버' : 'embedding');
  const field = box(kind).getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(field, 'first');
  const held = deferred<Response>(); f.state.post = held.promise;
  await user.click(box(kind).getAllByRole('button', { name: '저장' })[0]);
  await waitFor(() => expect(f.calls.some(call => call.path === (kind === 'judge' ? '/judge/settings' : '/retrieval/save'))).toBe(true));
  change(field, 'newer');
  const observed = kind === 'judge' ? { judge: { ...f.state.data.judge, mode: 'local', model: 'first' } } : { retrieval: { method: 'embedding', provider: 'gemini', model: 'first' } };
  await act(async () => held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1', ...observed })));
  expect(box(kind).getByRole('textbox', { name: '모델 이름' })).toBe(field);
  expect(field.value).toBe('newer');
});

it.each(['judge', 'retrieval'] as const)('keeps newer %s edits when the older save conflicts', async kind => {
  const f = mountSettings('/settings/accounts'), user = userEvent.setup();
  await screen.findByText('판정을 쓰지 않는 기능');
  await choose(kind === 'judge' ? '판정 방식' : '검색 방식', kind === 'judge' ? '로컬 서버' : 'embedding');
  const field = box(kind).getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(field, 'first');
  const held = deferred<Response>(); f.state.post = held.promise;
  await user.click(box(kind).getAllByRole('button', { name: '저장' })[0]);
  await waitFor(() => expect(f.calls.some(call => call.method === 'POST')).toBe(true));
  change(field, 'newer');
  await act(async () => held.resolve(Response.json({ error: 'external edit' }, { status: 409 })));
  expect(field.value).toBe('newer');
  expect(box(kind).getByRole('button', { name: '새로고침' })).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(1);
});

it('filters chat judge models to connected non-CLI accounts and listed models', async () => {
  const f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  expect(f.calls.some(call => call.path === '/api/settings/models')).toBe(false);
  await choose('판정 방식', '채팅 모델');
  await screen.findByText('연결된 계정의 모델만 고를 수 있습니다.');
  await userEvent.setup().click(screen.getByRole('button', { name: /^모델 선택 채팅 모델$/ }));
  expect(await screen.findByRole('option', { name: 'sol' })).toBeTruthy();
  expect(screen.queryByRole('option', { name: 'cli' })).toBeNull();
  expect(screen.queryByRole('option', { name: 'hidden' })).toBeNull();
});

it('keeps keys on failed save and newer edits on delayed success, cancels locally, and confirms deletion', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  const key = await screen.findByLabelText('Google API 키') as HTMLInputElement;
  expect(key.type).toBe('password'); expect(key.autocomplete).toBe('off');
  const area = within(key.closest('.settings-stack')!);
  change(key, 'bad'); f.state.status = 400;
  await user.click(area.getByRole('button', { name: '저장' }));
  await area.findByText('save refused');
  expect(key.value).toBe('bad'); expect(key.getAttribute('aria-invalid')).toBe('true');
  await user.click(area.getByRole('button', { name: '취소' }));
  expect(key.value).toBe(''); expect(area.queryByText('save refused')).toBeNull();
  f.state.status = 200;
  const held = deferred<Response>(); f.state.post = held.promise;
  change(key, 'first');
  await user.click(area.getByRole('button', { name: '저장' }));
  change(key, 'newer');
  f.state.data.judge = { ...f.state.data.judge, google_key: true };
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

it('confirms cap increases and unlimited costs but not decreases, and rejects invalid cap without retry', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  const cap = await screen.findByRole('spinbutton', { name: '월 상한 (USD)' });
  change(cap, '-1');
  expect(screen.getByText('월 상한은 0 이상의 유한한 금액이어야 합니다.')).toBeTruthy();
  expect(screen.queryByRole('button', { name: '다시 시도' })).toBeNull();
  change(cap, '10');
  let dialog = await screen.findByRole('dialog', { name: '월 상한 변경' }, { timeout: 2500 });
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(0);
  change(cap, '0');
  dialog = await screen.findByRole('dialog', { name: '월 상한 변경' }, { timeout: 2500 });
  expect(dialog.textContent).toContain('무제한');
  await user.click(within(dialog).getByRole('button', { name: '월 상한 변경' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(1));
  change(cap, '4');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(2), { timeout: 2500 });
  expect(screen.queryByRole('dialog', { name: '월 상한 변경' })).toBeNull();
});

it.each([2, 0])('confirms queued cap %s against the preceding completed decrease', async next => {
  const f = mountSettings('/settings/accounts'), user = userEvent.setup();
  const cap = await screen.findByRole('spinbutton', { name: '월 상한 (USD)' });
  const held = deferred<Response>(); f.state.post = held.promise;
  change(cap, '1');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(1), { timeout: 2500 });
  change(cap, String(next));
  f.state.post = null;
  f.state.data = { ...f.state.data, revision: 'r1', judge: { ...f.state.data.judge, monthly_usd_cap: 1 } };
  await act(async () => held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1', judge: f.state.data.judge })));
  const dialog = await screen.findByRole('dialog', { name: '월 상한 변경' }, { timeout: 2500 });
  expect(dialog.textContent).toContain('$1');
  expect(dialog.textContent).toContain(next === 0 ? '무제한' : '$2');
  expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(1);
  await user.click(within(dialog).getByRole('button', { name: '월 상한 변경' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/judge/cap')[1].body).toMatchObject({ monthly_usd_cap: next, revision: 'r1' });
});

it('recovers only the conflicted field and retains keys and unrelated forms even when recovery fails', async () => {
  const f = mountSettings('/settings/accounts'), user = userEvent.setup();
  const key = await screen.findByLabelText('Google API 키') as HTMLInputElement;
  change(key, 'keep-secret');
  await choose('검색 방식', 'embedding');
  const model = box('retrieval').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(model, 'keep-model');
  await user.click(screen.getByRole('link', { name: '알림', hidden: true }));
  const time = await screen.findByLabelText('시각') as HTMLInputElement;
  f.state.status = 409; change(time, '04:15');
  await box('retro').findByText('save refused', {}, { timeout: 2500 });
  f.state.status = 200; f.state.read = Promise.resolve(Response.json({ error: 'recovery failed' }, { status: 500 }));
  await user.click(box('retro').getByRole('button', { name: '새로고침' }));
  await screen.findByText(/recovery failed/);
  expect(time.value).toBe('04:15');
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect(screen.getByLabelText('Google API 키')).toBe(key); expect(key.value).toBe('keep-secret');
  expect(model.value).toBe('keep-model');
  await user.click(screen.getByRole('link', { name: '알림', hidden: true }));
  f.state.read = null; f.state.data.revision = 'r9';
  await user.click(box('retro').getByRole('button', { name: '새로고침' }));
  await waitFor(() => expect(time.value).toBe('03:00'));
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect(key.value).toBe('keep-secret'); expect(model.value).toBe('keep-model');
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1);
});

it('keeps explicit retrieval edits across tabs and saves only the selected provider fields', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  await screen.findByText('판정을 쓰지 않는 기능');
  await choose('검색 방식', 'embedding');
  await choose('Embedding 공급자', '로컬 Ollama');
  change(box('retrieval').getByRole('textbox', { name: '서버 주소' }), ' http://localhost:11434 ');
  change(box('retrieval').getByRole('textbox', { name: '모델 이름' }), ' embedding-model ');
  await user.click(screen.getByRole('link', { name: '실행 설정', hidden: true }));
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  expect((box('retrieval').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement).value).toBe(' embedding-model ');
  await user.click(box('retrieval').getByRole('button', { name: '저장' }));
  await waitFor(() => expect(f.calls.find(call => call.path === '/retrieval/save')?.body).toEqual({ method: 'embedding', provider: 'local', url: 'http://localhost:11434', model: 'embedding-model', revision: 'r0' }));
});
