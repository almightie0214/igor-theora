import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { useReload } from '../../header/ReloadBoundary';
import { useSettings, useSettingsForm } from './contract';
import { initialSettings, language, mountSettings } from './test-helpers';

beforeEach(language);
afterEach(() => { window.history.replaceState({}, '', '/'); });
const input = (name: string) => screen.getByRole('spinbutton', { name }) as HTMLInputElement;
const change = (node: HTMLElement, value: string) => fireEvent.change(node, { target: { value } });

it('loads general settings and cache aggregates, keeps the same input across SSE and disclosure changes', async () => {
  const user = userEvent.setup(), f = mountSettings();
  await screen.findByText('opus');
  const row = screen.getByText('opus').closest('tr')!;
  expect(row.textContent).toContain('3');
  expect(row.textContent).toContain('2,000');
  expect(row.textContent).toContain('압축 2');
  expect(row.textContent).toContain('앞부분 변경 1');
  const cache = input('대화 캐시 유지 시간');
  change(cache, '61'); cache.focus();
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings').length).toBeGreaterThan(1));
  expect(input('대화 캐시 유지 시간')).toBe(cache);
  expect(cache.value).toBe('61');
  expect(document.activeElement).toBe(cache);
  const toggle = screen.getByRole('button', { name: '실행 설정', hidden: true });
  fireEvent.click(toggle);
  fireEvent.keyDown(toggle, { key: 'Escape' });
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(cache.value).toBe('61');
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(0);
  // Switching tabs is navigation, not a write or replacement of the visited form.
  await user.click(screen.getByRole('link', { name: '알림', hidden: true }));
  await user.click(screen.getByRole('link', { name: '실행 설정', hidden: true }));
  expect(input('대화 캐시 유지 시간')).toBe(cache);
  expect(cache.value).toBe('61');
});

it('validates raw numbers, debounces valid values, preserves errors and retries only failed saves', async () => {
  const user = userEvent.setup(), f = mountSettings();
  await screen.findByText('opus');
  const parallel = input('최대 병렬작업 허용 설정값');
  for (const raw of ['', '0', '17', '2.5']) {
    change(parallel, raw);
    expect(screen.getByText('병렬 수는 1~16 정수입니다.')).toBeTruthy();
    expect(parallel.getAttribute('aria-invalid')).toBe('true');
  }
  expect(screen.queryByRole('button', { name: '다시 시도' })).toBeNull();
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);
  f.state.status = 400;
  change(parallel, '4'); change(parallel, '6');
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);
  await screen.findByText('save refused');
  expect(parallel.value).toBe('6');
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(1);
  f.state.status = 200;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(screen.queryByText('save refused')).toBeNull());
  expect(f.calls.filter(call => call.path === '/settings/limits').at(-1)?.body.max_parallel_tasks).toBe(6);
});

it('flushes pending settings on leaving the screen and links revisions between independent saves', async () => {
  const user = userEvent.setup(), f = mountSettings();
  await screen.findByText('opus');
  change(input('대화 캐시 유지 시간'), '12');
  change(input('최대 병렬작업 허용 설정값'), '4');
  await user.click(screen.getByRole('link', { name: 'Task 보드' }));
  await waitFor(() => expect(f.calls.filter(call => call.path.startsWith('/settings/'))).toHaveLength(2));
  const posts = f.calls.filter(call => call.path.startsWith('/settings/'));
  expect(posts[0].body).toEqual({ chat_minutes: 12, revision: 'r0' });
  expect(posts[1].body.revision).toBe('r0x');
});

it('shows settings read failure with old values and last confirmation, then recovers by retry', async () => {
  const user = userEvent.setup(), f = mountSettings();
  await screen.findByText('opus');
  f.state.read = Promise.resolve(Response.json({ error: 'read unavailable' }, { status: 500 }));
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await screen.findByText(/read unavailable/);
  expect(input('최대 병렬작업 허용 설정값').value).toBe('2');
  expect(screen.getByText(/마지막 확인/)).toBeTruthy();
  f.state.read = null;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(screen.queryByText(/read unavailable/)).toBeNull());
});

it('requests quota once per screen entry, not tabs or row updates, and never with stopped engine', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/execution', { running: true });
  await screen.findByText('opus');
  expect(f.calls.filter(call => call.path === '/quota/refresh')).toHaveLength(1);
  await user.click(screen.getByRole('link', { name: '알림', hidden: true }));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running', pid: 2 } }));
  expect(f.calls.filter(call => call.path === '/quota/refresh')).toHaveLength(1);
  f.unmount();
  const stopped = mountSettings(); await screen.findByText('opus');
  expect(stopped.calls.filter(call => call.path === '/quota/refresh')).toHaveLength(0);
});

it('accepts section slots whose explicit drafts survive late reads, tabs and cancelled edits', async () => {
  function CustomSection() {
    const { snapshot } = useSettings();
    const form = useSettingsForm('slot', String(snapshot.data?.revision));
    return <section><h2>Custom</h2><input aria-label="custom draft" value={form.value} onChange={event => form.change(event.currentTarget.value)} /></section>;
  }
  const user = userEvent.setup(), f = mountSettings('/settings/roles', { sections: [{ id: 'custom', tab: 'roles', order: 10, Component: CustomSection }] });
  const field = await screen.findByRole('textbox', { name: 'custom draft' }) as HTMLInputElement;
  change(field, 'draft'); field.focus();
  const held = deferred<Response>(); f.state.read = held.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await act(async () => held.resolve(Response.json({ ...f.state.data, revision: 'r9' })));
  expect(field.value).toBe('draft'); expect(document.activeElement).toBe(field);
  await user.click(screen.getByRole('link', { name: '실행 설정', hidden: true }));
  await user.click(screen.getByRole('link', { name: 'Role·모델', hidden: true }));
  expect(screen.getByRole('textbox', { name: 'custom draft' })).toBe(field);
  expect(field.value).toBe('draft');
});

it('settles pending saves before language reload and preserves invalid settings on cancel', async () => {
  function LanguageAction() {
    const reload = useReload();
    return <button onClick={() => { void reload.leave({ language: 'en' }); }}>change language</button>;
  }
  const user = userEvent.setup(), f = mountSettings('/settings/execution', { sections: [{ id: 'language', tab: 'execution', order: 40, Component: LanguageAction }] });
  await screen.findByText('opus');
  const held = deferred<Response>(); f.state.post = held.promise;
  change(input('대화 캐시 유지 시간'), '12');
  await user.click(screen.getByRole('button', { name: 'change language' }));
  expect(f.calls.filter(call => call.path === '/settings/cache')).toHaveLength(1);
  expect(f.calls.some(call => call.path === '/settings/language')).toBe(false);
  await act(async () => held.resolve(Response.json({ error: 'save refused' }, { status: 500 })));
  const dialog = await screen.findByRole('dialog', { name: '언어 변경' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(dialog.isConnected).toBe(false));
  expect(input('대화 캐시 유지 시간').value).toBe('12');
  expect(screen.getByText('save refused')).toBeTruthy();
  expect(f.calls.some(call => call.path === '/settings/language')).toBe(false);
});

it('saves retro frequency and time, reports run failure, and shows actual run status after retry', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/notify');
  await screen.findByRole('button', { name: '지금 한 번 실행' });
  const time = screen.getByLabelText('시각');
  change(time, ''); expect(screen.getByText('빈도와 시각을 확인하세요.')).toBeTruthy();
  change(time, '04:15');
  await waitFor(() => expect(f.calls.some(call => call.path === '/settings/retro')).toBe(true));
  f.state.status = 500;
  await user.click(screen.getByRole('button', { name: '지금 한 번 실행' }));
  await screen.findByText('save refused');
  f.state.status = 200;
  await user.click(screen.getByRole('button', { name: '지금 한 번 실행' }));
  await screen.findByText('실행 중');
  expect(screen.queryByText('save refused')).toBeNull();
});

it('groups cache statistics by provider display name, shows empty provider rows and collection start footer', async () => {
  mountSettings('/settings/execution', {
    providers: [
      { id: 'codex', name: 'Codex', connected: true },
      { id: 'claude', name: 'Claude', connected: true },
      { id: 'hive', name: 'Hive', connected: false },
    ],
  });
  await screen.findByText('opus');
  const grid = screen.getByRole('grid', { name: '프롬프트 캐시' });
  const rows = within(grid).getAllByRole('row').map(row => row.textContent ?? '');
  expect(rows.some(text => text.includes('Codex'))).toBe(true);
  expect(rows.some(text => text.includes('Claude'))).toBe(true);
  expect(rows.some(text => text.includes('Hive'))).toBe(true);
  expect(within(grid).getAllByText('최근 7일 기록 없음')).toHaveLength(2);
  expect(within(grid).queryByRole('button', { name: /Codex|Claude|Hive/ })).toBeNull();
  const note = document.querySelector('#cache-section p.settings-note')!;
  expect(note.textContent).toContain('집계 시작');
  expect(note.querySelector('time')?.getAttribute('datetime')).toBe('2026-01-01T00:00:00.000Z');
});

it('uses profiles=1 on accounts entry and login signals, but not on notify tab or off-screen reads', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/accounts');
  await screen.findByRole('heading', { name: '판정' });
  const settingsCalls = () => f.calls.filter(call => call.path === '/api/settings').map(call => call.full);
  expect(settingsCalls()).toEqual(['/api/settings?profiles=1']);

  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(settingsCalls()).toHaveLength(2));
  expect(settingsCalls().at(-1)).toBe('/api/settings?profiles=1');

  await user.click(screen.getByRole('link', { name: '알림', hidden: true }));
  await screen.findByRole('heading', { name: '자가개선' });
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(settingsCalls()).toHaveLength(3));
  expect(settingsCalls().at(-1)).toBe('/api/settings');
  act(() => f.store.tables({ project: 'A', tables: ['runs'] }));
  await waitFor(() => expect(settingsCalls()).toHaveLength(4));
  expect(settingsCalls().at(-1)).toBe('/api/settings');

  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  act(() => f.store.setVisible(false));
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  expect(settingsCalls()).toHaveLength(4);
  act(() => f.store.setVisible(true));
  await waitFor(() => expect(settingsCalls()).toHaveLength(5));
  expect(settingsCalls().at(-1)).toBe('/api/settings');
});

it('updates compaction slider display without saving on input, commits integer on change end, keeps value/focus across late reads, and keeps saved integer on other limit saves', async () => {
  const user = userEvent.setup(), f = mountSettings();
  await screen.findByText('opus');
  const slider = screen.getByRole('slider', { name: '압축 시작' }) as HTMLInputElement;
  expect(slider.value).toBe('50');

  // Input-only change updates display without posting /settings/limits.
  slider.focus();
  fireEvent.change(slider, { target: { value: '75' } });
  expect(slider.value).toBe('75');
  expect(screen.getByText('75%')).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);

  // A late /api/settings read arriving while dragging keeps the dragged display value and focus.
  const lateRead = deferred<Response>();
  f.state.read = lateRead.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await act(async () => lateRead.resolve(Response.json({ ...f.state.data, limits: { ...f.state.data.limits, compaction_percent: 55 } })));
  f.state.read = null;
  expect(slider.value).toBe('75');
  expect(document.activeElement).toBe(slider);

  // Committing via keyboard ArrowRight saves the integer compaction_percent.
  await user.keyboard('{ArrowRight}');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(1));
  const savedCompaction = f.calls.filter(call => call.path === '/settings/limits')[0].body.compaction_percent;
  expect(typeof savedCompaction).toBe('number');
  expect(Number.isInteger(savedCompaction)).toBe(true);
  expect(savedCompaction).toBe(80);
  expect(document.activeElement).toBe(slider);

  // Saving another limit preserves the saved integer compaction_percent in the payload.
  change(input('최대 병렬작업 허용 설정값'), '4');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/settings/limits')[1].body).toMatchObject({
    max_parallel_tasks: 4,
    compaction_percent: 80,
  });
});

it('shows default 20m human_wait guidance, preserves unrelated no_progress_window, and reports network save errors', async () => {
  const initial = initialSettings();
  initial.limits = { ...initial.limits, no_progress_window: 12 };
  function LimitsProbe() {
    const { snapshot } = useSettings();
    return <output data-testid="no-progress">{String(snapshot.data?.limits?.no_progress_window ?? '')}</output>;
  }
  const f = mountSettings('/settings/execution', {
    data: initial,
    sections: [{ id: 'limits-probe', tab: 'execution', order: 50, Component: LimitsProbe }],
  });
  await screen.findByText('opus');
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
  const humanWait = screen.getByRole('textbox', { name: '답변 대기 제한 시간' }) as HTMLInputElement;
  expect(humanWait.value).toBe('20m');
  expect(screen.getByText('사람 답을 기다릴 때만 적용됩니다. 기본 20m이며 새 대기부터 적용됩니다.')).toBeTruthy();

  change(humanWait, '30m');
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(1));
  expect(f.calls.filter(call => call.path === '/settings/limits')[0].body).toMatchObject({ human_wait: '30m' });
  expect(f.calls.filter(call => call.path === '/settings/limits')[0].body).not.toHaveProperty('no_progress_window');
  await waitFor(() => expect(f.state.data.revision).toBe('r0x'));
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
  expect(f.state.data.limits?.no_progress_window).toBe(12);

  // Network failure displays error alert, marks the field invalid, and offers retry.
  let failPost!: (reason: Error) => void;
  f.state.post = new Promise<Response>((_, reject) => { failPost = reject; });
  change(humanWait, '45m');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(2));
  failPost(new Error('network offline'));
  await screen.findByText('network offline');
  expect(humanWait.getAttribute('aria-invalid')).toBe('true');
  expect(screen.getByRole('button', { name: '다시 시도' })).toBeTruthy();
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
});
