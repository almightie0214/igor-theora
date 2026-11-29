import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { useReload } from '../../header/ReloadBoundary';
import { useSettings, useSettingsForm } from './contract';
import { initialSettings, language, mountSettings } from './test-helpers';

beforeEach(language);
afterEach(() => { vi.useRealTimers(); window.history.replaceState({}, '', '/'); });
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

it('validates raw numbers, commits on blur/Enter without saving while typing, reverts on failure and retries only failed saves', async () => {
  const user = userEvent.setup(), f = mountSettings();
  await screen.findByText('opus');
  const parallel = input('최대 병렬작업 허용 설정값');
  for (const raw of ['', '0', '17', '2.5']) {
    change(parallel, raw);
    expect(screen.getByText('병렬 수는 1~16 정수입니다.')).toBeTruthy();
    expect(parallel.getAttribute('aria-invalid')).toBe('true');
  }
  fireEvent.blur(parallel);
  expect(parallel.value).toBe('2.5');
  expect(screen.getByText('병렬 수는 1~16 정수입니다.')).toBeTruthy();
  expect(screen.queryByRole('button', { name: '다시 시도' })).toBeNull();
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);

  // Typing a valid value never posts while focused, even after 1s; same value or IME Enter never posts.
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  change(parallel, '2');
  fireEvent.blur(parallel);
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);

  f.state.status = 400;
  change(parallel, '4'); change(parallel, '6');
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);
  fireEvent.compositionStart(parallel);
  fireEvent.keyDown(parallel, { key: 'Enter' });
  fireEvent.compositionEnd(parallel);
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);

  vi.useRealTimers();
  fireEvent.keyDown(parallel, { key: 'Enter' });
  await screen.findByText('save refused');
  expect(parallel.value).toBe('2');
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(1);
  f.state.status = 200;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(screen.queryByText('save refused')).toBeNull());
  expect(parallel.value).toBe('6');
  expect(f.calls.filter(call => call.path === '/settings/limits').at(-1)?.body.max_parallel_tasks).toBe(6);

  // RawField commits on standalone blur during composition and does not leave Enter stuck.
  fireEvent.focus(parallel);
  fireEvent.compositionStart(parallel);
  change(parallel, '8');
  fireEvent.blur(parallel);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(3));
  expect(f.calls.filter(call => call.path === '/settings/limits')[2].body.max_parallel_tasks).toBe(8);
  fireEvent.focus(parallel);
  change(parallel, '9');
  fireEvent.keyDown(parallel, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(4));
  expect(f.calls.filter(call => call.path === '/settings/limits')[3].body.max_parallel_tasks).toBe(9);
});

it('flushes queued settings on leaving the screen and links revisions between independent saves', async () => {
  const user = userEvent.setup(), f = mountSettings();
  await screen.findByText('opus');
  const held = deferred<Response>(); f.state.post = held.promise;
  const cacheField = input('대화 캐시 유지 시간');
  const parallelField = input('최대 병렬작업 허용 설정값');
  change(cacheField, '12');
  fireEvent.blur(cacheField);
  change(parallelField, '4');
  fireEvent.blur(parallelField);
  await user.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ }));
  f.state.post = null;
  await act(async () => held.resolve(Response.json({ previous_revision: 'r0', revision: 'r0x' })));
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

it('settles pending saves before language reload and reverts failed save with error and retry on cancel', async () => {
  function LanguageAction() {
    const reload = useReload();
    return <button onClick={() => { void reload.leave({ language: 'en' }); }}>change language</button>;
  }
  const user = userEvent.setup(), f = mountSettings('/settings/execution', { sections: [{ id: 'language', tab: 'execution', order: 40, Component: LanguageAction }] });
  await screen.findByText('opus');
  const held = deferred<Response>(); f.state.post = held.promise;
  const cacheField = input('대화 캐시 유지 시간');
  change(cacheField, '12');
  fireEvent.blur(cacheField);
  await user.click(screen.getByRole('button', { name: 'change language' }));
  expect(f.calls.filter(call => call.path === '/settings/cache')).toHaveLength(1);
  expect(f.calls.some(call => call.path === '/settings/language')).toBe(false);
  await act(async () => held.resolve(Response.json({ error: 'save refused' }, { status: 500 })));
  const dialog = await screen.findByRole('dialog', { name: '언어 변경' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(dialog.isConnected).toBe(false));
  expect(input('대화 캐시 유지 시간').value).toBe('10');
  expect(screen.getByText('save refused')).toBeTruthy();
  expect(screen.getByRole('button', { name: '다시 시도' })).toBeTruthy();
  expect(f.calls.some(call => call.path === '/settings/language')).toBe(false);
});

it('saves retro frequency immediately and time on blur/Enter, reverts failed saves with retry, and reports run failure', async () => {
  const user = userEvent.setup(), f = mountSettings('/settings/notify');
  await screen.findByRole('button', { name: '지금 한 번 실행' });
  const time = screen.getByLabelText('시각') as HTMLInputElement;
  change(time, ''); expect(screen.getByText('빈도와 시각을 확인하세요.')).toBeTruthy();
  fireEvent.blur(time);
  expect(time.value).toBe('');
  expect(f.calls.filter(call => call.path === '/settings/retro')).toHaveLength(0);

  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  change(time, '04:15');
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls.filter(call => call.path === '/settings/retro')).toHaveLength(0);
  vi.useRealTimers();

  f.state.status = 500;
  fireEvent.blur(time);
  await screen.findByText('save refused');
  expect(time.value).toBe('03:00');
  f.state.status = 200;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(screen.queryByText('save refused')).toBeNull());
  expect(time.value).toBe('04:15');

  // Frequency choosing control saves immediately without a timer.
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings')).toHaveLength(2));
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  const freqButton = screen.getByRole('button', { name: /빈도/ });
  fireEvent.pointerDown(freqButton); fireEvent.pointerUp(freqButton); fireEvent.click(freqButton);
  const opt = screen.getByRole('option', { name: '3d' });
  fireEvent.pointerDown(opt); fireEvent.pointerUp(opt); fireEvent.click(opt);
  expect(f.calls.filter(call => call.path === '/settings/retro')).toHaveLength(3);
  expect(f.calls.filter(call => call.path === '/settings/retro')[2]?.body.retro).toEqual({ every: '3d', at: '04:15' });
  vi.useRealTimers();
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/settings').length).toBeGreaterThanOrEqual(3));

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

  // Committing via keyboard ArrowRight saves the integer compaction_percent immediately.
  await user.keyboard('{ArrowRight}');
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(1);
  const savedCompaction = f.calls.filter(call => call.path === '/settings/limits')[0].body.compaction_percent;
  expect(typeof savedCompaction).toBe('number');
  expect(Number.isInteger(savedCompaction)).toBe(true);
  expect(savedCompaction).toBe(80);
  expect(document.activeElement).toBe(slider);

  // Compaction save failure reverts slider value and shows error + retry inside #compaction-section.
  f.state.status = 500;
  await user.keyboard('{ArrowRight}');
  const compactionSection = within(document.getElementById('compaction-section')!);
  await compactionSection.findByText('save refused');
  expect(slider.value).toBe('80');
  f.state.status = 200;
  await user.click(compactionSection.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(compactionSection.queryByText('save refused')).toBeNull());
  expect(slider.value).toBe('85');

  // Saving another limit preserves the saved integer compaction_percent in the payload.
  const parallelField = input('최대 병렬작업 허용 설정값');
  change(parallelField, '4');
  fireEvent.blur(parallelField);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(4));
  expect(f.calls.filter(call => call.path === '/settings/limits')[3].body).toMatchObject({
    max_parallel_tasks: 4,
    compaction_percent: 85,
  });
});

it('shows default 20m human_wait guidance, preserves unrelated no_progress_window, and reverts failed timeout saves with retry', async () => {
  const initial = initialSettings();
  initial.limits = { ...initial.limits, no_progress_window: 12 };
  function LimitsProbe() {
    const { snapshot } = useSettings();
    return <output data-testid="no-progress">{String(snapshot.data?.limits?.no_progress_window ?? '')}</output>;
  }
  const user = userEvent.setup();
  const f = mountSettings('/settings/execution', {
    data: initial,
    sections: [{ id: 'limits-probe', tab: 'execution', order: 50, Component: LimitsProbe }],
  });
  await screen.findByText('opus');
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
  const humanWait = screen.getByRole('textbox', { name: '답변 대기 제한 시간' }) as HTMLInputElement;
  const idle = screen.getByRole('textbox', { name: '명령 무출력 한도' }) as HTMLInputElement;
  expect(humanWait.value).toBe('20m');
  expect(screen.getByText('사람 답을 기다릴 때만 적용됩니다. 기본 20m이며 새 대기부터 적용됩니다.')).toBeTruthy();

  // Typing never writes until Enter or blur.
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  change(humanWait, '30m');
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(0);
  vi.useRealTimers();

  fireEvent.blur(humanWait);
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(1));
  expect(f.calls.filter(call => call.path === '/settings/limits')[0].body).toMatchObject({ human_wait: '30m' });
  expect(f.calls.filter(call => call.path === '/settings/limits')[0].body).not.toHaveProperty('no_progress_window');
  await waitFor(() => expect(f.state.data.revision).toBe('r0x'));
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
  expect(f.state.data.limits?.no_progress_window).toBe(12);

  // Network failure displays error alert, reverts to saved '30m', marks field invalid, and succeeds on retry.
  let failPost!: (reason: Error) => void;
  f.state.post = new Promise<Response>((_, reject) => { failPost = reject; });
  change(humanWait, '45m');
  fireEvent.keyDown(humanWait, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(2));
  f.state.post = null;
  failPost(new Error('network offline'));
  await screen.findByText('network offline');
  expect(humanWait.value).toBe('30m');
  expect(humanWait.getAttribute('aria-invalid')).toBe('true');
  expect(screen.getByTestId('no-progress').textContent).toBe('12');
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(screen.queryByText('network offline')).toBeNull());
  expect(humanWait.value).toBe('45m');

  // Same commit-on-blur and failure revert for run_idle_timeout.
  f.state.status = 500;
  change(idle, '15m');
  fireEvent.blur(idle);
  await screen.findByText('save refused');
  expect(idle.value).toBe('30m');
  f.state.status = 200;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(screen.queryByText('save refused')).toBeNull());
  expect(idle.value).toBe('15m');
});

it('isolates IME composition state per judge/retrieval input and commits on blur during composition', async () => {
  const user = userEvent.setup({ delay: null }), f = mountSettings('/settings/accounts');
  const box = (id: string) => within(document.getElementById(id)!);
  const pick = async (label: string, option: string) => {
    await user.click(screen.getByRole('button', { name: new RegExp(label) }));
    await user.click(await screen.findByRole('option', { name: option }));
  };
  await screen.findByText('판정을 쓰지 않는 기능');

  // Judge local fields: separate composing refs per input, plus standalone blur commit.
  await pick('판정 방식', '로컬 서버');
  const judgeUrl = box('judge').getByRole('textbox', { name: '서버 주소' }) as HTMLInputElement;
  const judgeModel = box('judge').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  fireEvent.focus(judgeUrl);
  fireEvent.compositionStart(judgeUrl);
  change(judgeUrl, 'http://localhost:8000');
  // Sibling input's Enter is unaffected by the first input's composing state.
  fireEvent.focus(judgeModel);
  change(judgeModel, 'llama-a');
  fireEvent.keyDown(judgeModel, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(1));
  expect(f.calls.filter(call => call.path === '/judge/settings')[0].body).toMatchObject({ mode: 'local', url: 'http://localhost:8000', model: 'llama-a' });

  fireEvent.focus(judgeModel);
  fireEvent.compositionStart(judgeModel);
  change(judgeModel, '나래');
  fireEvent.blur(judgeModel);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/judge/settings')[1].body).toMatchObject({ model: '나래' });
  fireEvent.focus(judgeModel);
  change(judgeModel, 'llama-b');
  fireEvent.keyDown(judgeModel, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(3));
  expect(f.calls.filter(call => call.path === '/judge/settings')[2].body).toMatchObject({ model: 'llama-b' });

  // Retrieval local fields: separate composing refs per input, plus WebKit blur->compositionEnd commit.
  await pick('검색 방식', 'embedding');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1));
  await pick('Embedding 공급자', '로컬 Ollama');
  const retModel = box('retrieval').getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  const retUrl = box('retrieval').getByRole('textbox', { name: '서버 주소' }) as HTMLInputElement;
  fireEvent.focus(retModel);
  fireEvent.compositionStart(retModel);
  change(retModel, 'nomic-a');
  fireEvent.focus(retUrl);
  change(retUrl, 'http://localhost:11434');
  fireEvent.keyDown(retUrl, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/retrieval/save')[1].body).toMatchObject({ provider: 'local', model: 'nomic-a', url: 'http://localhost:11434' });

  fireEvent.focus(retModel);
  fireEvent.compositionStart(retModel);
  change(retModel, '임베딩');
  fireEvent.blur(retModel);
  fireEvent.compositionEnd(retModel);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(3));
  expect(f.calls.filter(call => call.path === '/retrieval/save')[2].body).toMatchObject({ model: '임베딩' });
});

it('cancels conflicted compaction slider on revert and preserves conflict reload on blur across retro, limits, judge, and retrieval', async () => {
  const user = userEvent.setup({ delay: null }), f = mountSettings();
  await screen.findByText('opus');

  // Compaction slider revert cancels conflict without posting.
  const slider = screen.getByRole('slider', { name: '압축 시작' }) as HTMLInputElement;
  const compactionSection = within(document.getElementById('compaction-section')!);
  f.state.status = 409;
  f.state.read = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  slider.focus();
  await user.keyboard('{ArrowRight}');
  await compactionSection.findByRole('button', { name: '새로고침' });
  expect(slider.value).toBe('55');
  await user.keyboard('{ArrowLeft}');
  expect(slider.value).toBe('50');
  expect(compactionSection.queryByRole('button', { name: '새로고침' })).toBeNull();
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(1);

  // useCommitField (limits-parallel): Enter->409 then clicking 새로고침 (blur before click) reloads without resending.
  const parallel = input('최대 병렬작업 허용 설정값');
  const limitsSection = within(document.getElementById('limits-section')!);
  parallel.focus();
  change(parallel, '4');
  fireEvent.keyDown(parallel, { key: 'Enter' });
  const limitsReload = await limitsSection.findByRole('button', { name: '새로고침' });
  const limitsPosts = f.calls.filter(call => call.path === '/settings/limits').length;
  f.state.read = null;
  f.state.data = { ...f.state.data, revision: 'r-lim', limits: { ...f.state.data.limits, max_parallel_tasks: 7 } };
  await user.click(limitsReload);
  await waitFor(() => expect(parallel.value).toBe('7'));
  expect(f.calls.filter(call => call.path === '/settings/limits')).toHaveLength(limitsPosts);

  // RetroSection (#retro-at): Enter->409 does not auto-reload; clicking 새로고침 blurs input without resending and reloads.
  await user.click(screen.getByRole('link', { name: '알림', hidden: true }));
  const retroTime = await screen.findByLabelText('시각') as HTMLInputElement;
  retroTime.focus();
  change(retroTime, '04:15');
  fireEvent.keyDown(retroTime, { key: 'Enter' });
  const retroReload = await within(document.getElementById('retro')!).findByRole('button', { name: '새로고침' });
  const retroPosts = f.calls.filter(call => call.path === '/settings/retro').length;
  f.state.data = { ...f.state.data, revision: 'r-ret', retro: { ...f.state.data.retro, at: '05:30' } };
  await user.click(retroReload);
  await waitFor(() => expect(retroTime.value).toBe('05:30'));
  expect(f.calls.filter(call => call.path === '/settings/retro')).toHaveLength(retroPosts);

  // JudgeCap + JudgeMethod + RetrievalSection: Enter->409 then blur/새로고침 neither reopens modal nor resends stale revision.
  await user.click(screen.getByRole('link', { name: 'Provider 계정', hidden: true }));
  const cap = await screen.findByRole('spinbutton', { name: '월 상한 (USD)' }) as HTMLInputElement;
  f.state.read = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  cap.focus();
  change(cap, '12');
  fireEvent.keyDown(cap, { key: 'Enter' });
  const dialog = await screen.findByRole('dialog', { name: '월 상한 변경' });
  await user.click(within(dialog).getByRole('button', { name: '월 상한 변경' }));
  const judgeBox = within(document.getElementById('judge')!);
  const capReload = await judgeBox.findByRole('button', { name: '새로고침' });
  const capPosts = f.calls.filter(call => call.path === '/judge/cap').length;
  cap.focus();
  fireEvent.blur(cap);
  expect(screen.queryByRole('dialog', { name: '월 상한 변경' })).toBeNull();
  f.state.read = null;
  f.state.data = { ...f.state.data, revision: 'r-cap', judge: { ...f.state.data.judge, monthly_usd_cap: 9 } };
  await user.click(capReload);
  await waitFor(() => expect(cap.value).toBe('9'));
  expect(f.calls.filter(call => call.path === '/judge/cap')).toHaveLength(capPosts);

  const pick = async (label: string, option: string) => {
    await user.click(screen.getByRole('button', { name: new RegExp(label) }));
    await user.click(await screen.findByRole('option', { name: option }));
  };
  f.state.status = 200;
  await pick('판정 방식', '로컬 서버');
  const judgeUrl = judgeBox.getByRole('textbox', { name: '서버 주소' }) as HTMLInputElement;
  const judgeModel = judgeBox.getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  change(judgeUrl, 'http://localhost:8000');
  change(judgeModel, 'llama-a');
  f.state.status = 409;
  f.state.read = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  judgeModel.focus();
  fireEvent.keyDown(judgeModel, { key: 'Enter' });
  const judgeReload = await judgeBox.findByRole('button', { name: '새로고침' });
  const judgePosts = f.calls.filter(call => call.path === '/judge/settings').length;
  f.state.read = null;
  f.state.data = { ...f.state.data, revision: 'r-j', judge: { ...f.state.data.judge, mode: 'local', url: 'http://localhost:8000', model: 'llama-srv' } };
  await user.click(judgeReload);
  await waitFor(() => expect(judgeModel.value).toBe('llama-srv'));
  expect(f.calls.filter(call => call.path === '/judge/settings')).toHaveLength(judgePosts);

  f.state.status = 200;
  await pick('검색 방식', 'embedding');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(1));
  const retBox = within(document.getElementById('retrieval')!);
  const retModel = retBox.getByRole('textbox', { name: '모델 이름' }) as HTMLInputElement;
  f.state.status = 409;
  f.state.read = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  retModel.focus();
  change(retModel, 'embed-x');
  fireEvent.keyDown(retModel, { key: 'Enter' });
  const retReload = await retBox.findByRole('button', { name: '새로고침' });
  const retPosts = f.calls.filter(call => call.path === '/retrieval/save').length;
  f.state.read = null;
  f.state.data = { ...f.state.data, revision: 'r-r', retrieval: { method: 'embedding', provider: 'gemini', model: 'embed-srv' } };
  await user.click(retReload);
  await waitFor(() => expect(retModel.value).toBe('embed-srv'));
  expect(f.calls.filter(call => call.path === '/retrieval/save')).toHaveLength(retPosts);
});
