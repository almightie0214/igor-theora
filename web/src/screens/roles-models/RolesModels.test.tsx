import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { catalog, entry, initial, mount } from './test-helpers';

const roles = () => screen.getByRole('grid', { name: '역할별 모델' });
const models = () => screen.getByRole('grid', { name: '사용 모델' });
const roleRow = (model: string) => within(roles()).getByRole('row', { name: new RegExp(`\\b${model}\\b`) });
const modelRow = (key: string) => within(models()).getByRole('checkbox', { name: key }).closest('tr')!;
async function flush(f: Awaited<ReturnType<typeof mount>>) { await act(() => f.controller.flush()); }

it('opens the roles section without writes, exposes connected CLI/unlisted choices, and restores picker focus', async () => {
  const f = await mount(), user = userEvent.setup();
  const trigger = within(roleRow('sol')).getByRole('button', { name: 'sol 모델' });
  await user.click(trigger);
  expect(screen.getByRole('option', { name: /retired/ })).toBeTruthy();
  expect(screen.getByRole('option', { name: /manual/ })).toBeTruthy();
  expect(screen.queryByRole('option', { name: 'extra' })).toBeNull();
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement === trigger).toBe(true));
  expect(f.posts()).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  expect(screen.getByRole('checkbox', { name: 'codex:sol' }).hasAttribute('disabled')).toBe(true);
  const before = f.posts().length;
  await user.click(within(modelRow('codex:sol')).getByRole('button', { name: 'sol' }));
  await user.click(within(modelRow('codex:sol')).getByRole('button', { name: 'sol' }));
  expect(f.posts()).toHaveLength(before);
});
it('adds a chain entry only after its model has been selected', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getAllByRole('button', { name: '모델 추가' })[0]); await flush(f);
  expect(f.posts()).toHaveLength(0);
  expect(screen.getByRole('listbox')).toBeTruthy();
  await user.click(screen.getByRole('option', { name: 'unknown' })); await flush(f);
  expect(f.posts().at(-1)?.body.entries).toEqual([entry(), entry('unknown')]);
});
it('keeps sorted edits attached to saved indexes and only reorders the default chain', async () => {
  const data = initial(); data.roles = { ...data.roles, implementer: [entry(), entry('unknown')] };
  const f = await mount(data), user = userEvent.setup();
  const firstMenu = within(roleRow('sol')).getByRole('button', { name: '순서' });
  await user.click(firstMenu); await user.click(screen.getByRole('menuitem', { name: '아래로' })); await flush(f);
  expect((f.posts().at(-1)?.body.entries as { model: string }[]).map(item => item.model)).toEqual(['unknown', 'sol']);
  await user.click(within(roles()).getByRole('button', { name: '모델' }));
  expect(within(roleRow('sol')).getByRole('button', { name: '순서 이동' }).hasAttribute('disabled')).toBe(true);
  await user.click(within(roleRow('sol')).getByRole('button', { name: '빠른 모드' })); await flush(f);
  expect((f.posts().at(-1)?.body.entries as { model: string }[]).map(item => item.model)).toEqual(['unknown', 'sol']);
  expect((f.posts().at(-1)?.body.entries as { service_tier?: string }[])[1].service_tier).toBe('priority');
});
it('turns an optional multi-entry role off atomically', async () => {
  const data = initial(); data.roles = { ...data.roles, retro: [entry('first'), entry('second')] };
  const f = await mount(data), user = userEvent.setup();
  await user.click(within(roleRow('first')).getByRole('button', { name: 'first 모델' })); await user.click(screen.getByRole('option', { name: '끄기' })); await flush(f);
  expect(f.posts().at(-1)?.body).toEqual({ role: 'retro', before: [entry('first'), entry('second')], entries: [] });
});
it('commits effort only on a finished interaction, retains unsupported values and failed saves for retry', async () => {
  const f = await mount(), user = userEvent.setup();
  const slider = within(roleRow('sol')).getByRole('slider');
  fireEvent.change(slider, { target: { value: '0' } }); expect(f.posts()).toHaveLength(0);
  f.state.status = 400;
  await user.click(within(roleRow('sol')).getByRole('button', { name: '빠른 모드' })); await flush(f);
  expect(screen.getByRole('alert').textContent).toContain('refused');
  expect((f.controller.getSnapshot().data?.roles as typeof f.state.data.roles)?.implementer[0].service_tier).toBe('priority');
  f.state.status = 200; await user.click(screen.getByRole('button', { name: '다시 시도' })); await flush(f);
  expect(screen.queryByRole('alert')).toBeNull();
  expect(within(roleRow('retired')).queryByRole('slider')).toBeNull();
  expect(roleRow('retired').textContent).toContain('지원 미확인');
  await user.click(slider); await user.keyboard('{ArrowRight}'); await flush(f);
  expect((f.posts().at(-1)?.body.entries as { effort: string }[])[0].effort).not.toBe('high');
});
it('marks model window and strength cells that come from configured values rather than the provider', async () => {
  await mount(); const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  const cell = (key: string, part: 'window' | 'efforts') => within(modelRow(key)).getAllByRole('gridcell').find(node => node.dataset.column === part)!;
  const notes = (key: string, part: 'window' | 'efforts') => [...cell(key, part).querySelectorAll('small')].map(node => node.textContent);
  expect(cell('codex:sol', 'window').textContent).toBe('100'); expect(notes('codex:sol', 'window')).toEqual([]);
  expect(notes('codex:sol', 'efforts')).toEqual([]);
  expect(cell('codex:unknown', 'window').textContent).toBe('300설정값'); expect(notes('codex:unknown', 'window')).toEqual(['설정값']);
  expect(cell('codex:unknown', 'efforts').textContent).toBe('미확인'); expect(notes('codex:unknown', 'efforts')).toEqual([]);
});
it('filters model rows in memory and preserves search/caret/scroll and refreshed catalog failures', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(screen.getByRole('button', { name: '쓰는 모델만' }));
  const search = screen.getByRole('searchbox', { name: '모델 찾기' }) as HTMLInputElement;
  await user.type(search, 'UnK'); search.setSelectionRange(1, 2);
  const scroller = screen.getByRole('region', { name: '사용 모델 표 가로 스크롤' }); scroller.scrollLeft = 80;
  act(() => f.store.rows({ source: 'A', tasks: [{ id: 'task', status: 'running' }] }));
  expect(document.activeElement).toBe(search); expect(search.selectionStart).toBe(1); expect(search.selectionEnd).toBe(2);
  expect(screen.queryByRole('checkbox', { name: 'codex:extra' })).toBeNull();
  expect(scroller.scrollLeft).toBe(80);
  f.state.read = Promise.resolve(Response.json({ error: 'catalog refused' }, { status: 500 }));
  await user.click(screen.getByRole('button', { name: '새 모델 갱신' })); await screen.findByText(/catalog refused/);
  expect(screen.getByRole('checkbox', { name: 'codex:unknown' })).toBeTruthy();
  f.state.read = null; f.state.live = { ...catalog(), codex: [...catalog().codex!, { id: 'new-model' }] };
  await user.click(screen.getByRole('button', { name: '새 모델 갱신' }));
  await waitFor(() => expect(screen.queryByText(/catalog refused/)).toBeNull());
  fireEvent.change(search, { target: { value: 'new-model' } }); await screen.findByText('새 모델');
  expect(f.posts()).toHaveLength(0);
  fireEvent.change(search, { target: { value: 'no match' } }); expect(screen.getByText('일치하는 모델 없음')).toBeTruthy();
});
it('validates raw windows and preserves field focus through saving', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  const opener = within(modelRow('codex:unknown')).getByRole('button', { name: '창 지정' }); await user.click(opener);
  const field = screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' });
  await user.clear(field); await user.type(field, '-'); await flush(f); const count = f.posts().length;
  expect(field.getAttribute('aria-invalid')).toBe('true');
  fireEvent.change(field, { target: { value: '555' } }); await flush(f);
  expect((f.posts().at(-1)?.body.capabilities as Record<string, { context_tokens: number }>)['codex:unknown'].context_tokens).toBe(555);
  expect(f.posts().length).toBeGreaterThan(count); expect(document.activeElement).toBe(field);
});
it('saves supported strengths in fixed order and clears manual abilities', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  const opener = within(modelRow('codex:unknown')).getByRole('button', { name: '지원 강도 지정' }); await user.click(opener);
  const dialog = screen.getByRole('dialog', { name: 'unknown' });
  await user.click(within(dialog).getByRole('checkbox', { name: 'low' }));
  await user.click(within(dialog).getByRole('checkbox', { name: 'high' })); await flush(f);
  expect((f.posts().at(-1)?.body.capabilities as Record<string, { reasoning_efforts: string[] }>)['codex:unknown'].reasoning_efforts).toEqual(['low', 'high']);
  await user.click(screen.getByRole('button', { name: '지우기' })); await flush(f);
  expect((f.posts().at(-1)?.body.capabilities as Record<string, unknown>)['codex:unknown']).toEqual({ context_tokens: 0, reasoning_efforts: [], service_tiers: null });
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement === opener).toBe(true));
});
it('keeps CLI model capability editing manual-only', async () => {
  await mount(); const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(within(modelRow('claudecode:manual')).getByRole('button', { name: '창 지정' }));
  expect(screen.queryByRole('button', { name: '창 측정' })).toBeNull(); expect(screen.queryByRole('button', { name: '강도 측정' })).toBeNull();
  await user.keyboard('{Escape}');
});
it('measures each unknown part separately and autosaves measured abilities', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(within(modelRow('codex:unknown')).getByRole('button', { name: '창 지정' }));
  await user.click(screen.getByRole('button', { name: '창 측정' }));
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' }).getAttribute('value')).toBe('4096'));
  await flush(f); expect(f.posts().find(call => call.path === '/settings/models/measure')?.body).toEqual({ provider: 'codex', model: 'unknown', window: true, efforts: false });
  await user.click(screen.getByRole('button', { name: '강도 측정' })); await flush(f);
  expect(f.posts().filter(call => call.path === '/settings/models/measure').at(-1)?.body).toEqual({ provider: 'codex', model: 'unknown', window: false, efforts: true });
  expect((f.posts().filter(call => call.path === '/settings/models').at(-1)!.body.capabilities as Record<string, unknown>)['codex:unknown']).toEqual({ context_tokens: 4096, reasoning_efforts: ['low', 'high'], service_tiers: null });
});
it('retains stored abilities after failed measurement and aborts measurement on dismissal', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(within(modelRow('codex:unknown')).getByRole('button', { name: '창 지정' }));
  f.state.measure = { context_tokens: 0, window_error: 'window failed' };
  await user.click(screen.getByRole('button', { name: '창 측정' })); await screen.findByText('측정 실패 (window failed)'); await flush(f);
  expect(f.posts().filter(call => call.path === '/settings/models')).toHaveLength(0);
  expect((screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' }) as HTMLInputElement).value).toBe('300');
  const held = f.deferred<Response>(); f.state.measurePost = held.promise;
  await user.click(screen.getByRole('button', { name: '창 측정' }));
  expect(screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' }).hasAttribute('disabled')).toBe(true);
  await user.keyboard('{Escape}'); await waitFor(() => expect(f.state.measureSignal?.aborted).toBe(true));
  held.resolve(Response.json({ context_tokens: 777 }));
  await act(() => Promise.resolve()); expect(screen.queryByRole('dialog')).toBeNull();
});

it('closes ModelEditor when collapsing the models table while keeping save errors and unsaved window drafts', async () => {
  const f = await mount(), user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(within(modelRow('codex:unknown')).getByRole('button', { name: '창 지정' }));
  const field = screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' }) as HTMLInputElement;
  f.state.status = 500;
  fireEvent.change(field, { target: { value: '555' } }); await flush(f);
  await screen.findByText(/refused/);

  // Collapse the models table directly while ModelEditor is open: popover closes,
  // save error remains visible outside hidden body, and reopening keeps the unsaved draft value.
  fireEvent.click(screen.getByRole('button', { name: '사용 모델 접기' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'unknown' })).toBeNull());
  expect(screen.getByRole('alert').textContent).toContain('refused');

  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(within(modelRow('codex:unknown')).getByRole('button', { name: '창 지정' }));
  const reopened = screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' }) as HTMLInputElement;
  expect(reopened.value).toBe('555');

  // An invalid unsaved draft also survives collapsing and reopening the table.
  fireEvent.change(reopened, { target: { value: '999-' } });
  fireEvent.click(screen.getByRole('button', { name: '사용 모델 접기' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'unknown' })).toBeNull());
  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(within(modelRow('codex:unknown')).getByRole('button', { name: '창 지정' }));
  expect((screen.getByRole('textbox', { name: 'unknown 컨텍스트 창 (토큰)' }) as HTMLInputElement).value).toBe('999-');
});

it('reflects measure and clear results immediately on the role row window and effort slider without saving roles', async () => {
  const data = initial();
  data.roles = { ...data.roles, implementer: [entry('unknown')] };
  const f = await mount(data), user = userEvent.setup();
  expect(within(roleRow('unknown')).queryByRole('slider')).toBeNull();
  expect(roleRow('unknown').textContent).toContain('300');

  await user.click(screen.getByRole('button', { name: '사용 모델 펼치기' }));
  await user.click(within(modelRow('codex:unknown')).getByRole('button', { name: '창 지정' }));
  await user.click(screen.getByRole('button', { name: '창 측정' }));
  await waitFor(() => expect(roleRow('unknown').textContent).toContain('4,096'));
  await user.click(screen.getByRole('button', { name: '강도 측정' }));
  await waitFor(() => expect(within(roleRow('unknown')).getByRole('slider')).toBeTruthy());
  await flush(f);

  await user.click(screen.getByRole('button', { name: '지우기' }));
  await waitFor(() => expect(within(roleRow('unknown')).queryByRole('slider')).toBeNull());
  expect(roleRow('unknown').textContent).not.toContain('4,096');
  await flush(f);
  expect(f.posts().filter(call => call.path === '/settings/roles')).toHaveLength(0);
});

it('shows one model picker row per empty required role and setting implementer does not fill reviewer', async () => {
  const data = initial();
  data.roles = { implementer: [], reviewer: [], retro: [], checker: [], librarian: [] };
  const f = await mount(data), user = userEvent.setup();
  const triggers = within(roles()).getAllByRole('button', { name: '모델 선택 모델' });
  expect(triggers).toHaveLength(5);

  await user.click(triggers[0]);
  await user.click(await screen.findByRole('option', { name: 'sol' }));
  await flush(f);
  expect(f.posts().filter(call => call.path === '/settings/roles').map(call => call.body.role)).toEqual(['implementer']);
  expect(within(roles()).getAllByRole('button', { name: '모델 선택 모델' })).toHaveLength(4);
  expect(within(roleRow('sol')).getByRole('button', { name: 'sol 모델' })).toBeTruthy();
});

it('places server error index on its row under sort, keeps out-of-range/late errors on the role mark, and preserves array order on sorted delete', async () => {
  const data = initial();
  data.roles = { ...data.roles, implementer: [entry('sol'), entry('unknown'), entry('manual')] };
  const f = await mount(data), user = userEvent.setup();

  // Sort by model ascending -> visual order: manual (idx 2), sol (idx 0), unknown (idx 1).
  await user.click(within(roles()).getByRole('button', { name: '모델' }));
  f.state.status = 400;
  f.state.post = Promise.resolve(Response.json({ error: 'roles.implementer[1]: 창을 모른다' }, { status: 400 }));
  await user.click(within(roleRow('sol')).getByRole('button', { name: '빠른 모드' }));
  await flush(f);
  expect(within(roleRow('unknown')).getByRole('alert').textContent).toContain('roles.implementer[1]');
  expect(within(roleRow('sol')).queryByRole('alert')).toBeNull();
  expect(within(roleRow('manual')).queryByRole('alert')).toBeNull();

  // An out-of-range/unmatched error index stays on the role group SaveState instead of disappearing.
  f.state.post = Promise.resolve(Response.json({ error: 'roles.implementer[9]: late mismatch' }, { status: 400 }));
  await user.click(within(roleRow('sol')).getByRole('button', { name: '빠른 모드' }));
  await flush(f);
  expect(within(roleRow('unknown')).queryByRole('alert')).toBeNull();
  expect(within(roles()).getByRole('alert').textContent).toContain('roles.implementer[9]');

  // Deleting while sorted preserves underlying array order.
  f.state.status = 200; f.state.post = null;
  await user.click(within(roleRow('unknown')).getByRole('button', { name: '순서' }));
  await user.click(screen.getByRole('menuitem', { name: '삭제' }));
  await flush(f);
  expect((f.posts().at(-1)?.body.entries as { model: string }[]).map(item => item.model)).toEqual(['sol', 'manual']);
});
