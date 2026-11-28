import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { deferred } from '../../data/test-helpers';
import { TablePreferences, TablePreferencesProvider } from '../../parts/table';
import { markdownPlace } from '../../parts/surfaces/markdown-place';
import { ReportTables } from './ReportTables';
import { mountCompare, report } from './test-helpers';

it('opens the comparison list with progress, model arms, results and source-preserving report links', async () => {
  mountCompare();
  const table = await screen.findByRole('grid', { name: '비교 목록' });
  expect(within(table).getByRole('link', { name: 'G-12 · 샘플 비교' }).getAttribute('href')).toBe('/compare/report/G-12?project=B');
  expect(table.textContent).toContain('a codex/impl');
  expect(table.textContent).toContain('전체 2 / 완료 1');
  expect(table.textContent).toContain('심판 pass 1');
  const user = userEvent.setup();
  const heading = within(table).getByRole('button', { name: '비교' });
  await user.click(heading);
  expect(heading.closest('th')?.getAttribute('aria-sort')).toBe('ascending');
  const row = within(table).getAllByRole('row')[1];
  act(() => row.focus()); await user.keyboard('{Enter}');
  await screen.findByRole('grid', { name: '비교 쌍 결과' });
  expect(window.location.pathname + window.location.search).toBe('/compare/report/G-12?project=B');
});

it('shows the empty list after comparison membership changes without removing its creation action', async () => {
  const { state, store } = mountCompare();
  await screen.findByRole('link', { name: 'G-12 · 샘플 비교' });
  state.list = [];
  act(() => store.tables({ project: 'B', tables: ['task_edges'] }));
  await screen.findByText('비교가 없습니다.');
  expect(screen.getByRole('button', { name: '비교 만들기' })).toBeTruthy();
});

describe('comparison report', () => {
  it.each([null, 0, 0.5])('preserves the report metrics, fallback roles, pair outcomes and unknown cache for %s', async cacheRate => {
    const data = report(); data.summary = [{ ...data.summary[0], cache_rate: cacheRate }];
    mountCompare('/compare/report/G-12?project=B', data);
    const arms = await screen.findByRole('grid', { name: 'arm 구성' });
    expect(arms.textContent).toContain('claude/next'); expect(arms.textContent).toContain('codex/review');
    expect(arms.textContent).toContain('delegate'); expect(arms.textContent).toContain('123456789');
    const summary = screen.getByRole('grid', { name: '비교 arm 요약' });
    expect(summary.textContent).toContain('failed: 1'); expect(summary.textContent).toContain('1/2');
    const cost = screen.getByRole('grid', { name: '비용 · 시간' });
    expect(cost.textContent).toContain('12345');
    const unknown = within(cost).getByLabelText('수치별 제공 여부 미확인'); expect(unknown.textContent).toBe('—');
    const row = within(screen.getByRole('grid', { name: '쌍 비교' })).getAllByRole('row')[1];
    expect(within(row).getByRole('rowheader').textContent).toBe('b');
    expect(within(row).getAllByRole('gridcell').map(cell => cell.textContent)).toEqual(['1', '1', '0', '0', '-1', '2', '30', '2']);
    const pairs = screen.getByRole('grid', { name: '비교 쌍 결과' });
    expect(within(pairs).getByRole('link', { name: /G-9\/T-2/ }).getAttribute('href')).toBe('/task/G-9/T-2?source=B');
    const result = within(pairs).getByRole('link', { name: /pass \(2\)/ });
    expect(result.textContent).toContain('123 토큰'); expect(result.getAttribute('href')).toBe('/task/G-12/T-21?source=B');
    expect(within(pairs).getByRole('link', { name: /실행 3.*질문 4/ }).textContent).toContain('시도 2');
    expect(screen.getByRole('link', { name: 'JSON' }).getAttribute('href')).toBe('/api/compare/report/G-12?project=B');
    expect(screen.getByRole('link', { name: 'G-12' }).getAttribute('href')).toBe('/goal/G-12?project=B');
    expect(screen.getByRole('heading', { level: 2, name: '샘플 비교' })).toBeTruthy();
    const user = userEvent.setup(); await user.click(unknown);
    expect(screen.getByRole('dialog', { name: '수치별 제공 여부 미확인' }).textContent).toContain('수치별 제공 여부 미확인');
    await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(unknown));
  });

  it.each([true, false])('confirms goal control once and waits for SSE before the reverse action (stopped %s)', async stopped => {
    const data = { ...report(), stopped };
    const { state, calls, store, show } = mountCompare('/compare/report/G-12?project=B', data), user = userEvent.setup();
    const label = stopped ? '시작' : '일시정지';
    await user.click(await screen.findByRole('button', { name: label }));
    expect(calls.filter(call => call.method === 'POST')).toHaveLength(0);
    const response = deferred<Response>(); state.post = response.promise;
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: label }));
    expect(calls.filter(call => call.method === 'POST')).toEqual([{ path: '/run/goal?project=B', method: 'POST', body: { goal: 'G-12', action: stopped ? 'start' : 'stop' } }]);
    await act(async () => response.resolve(Response.json({})));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByRole('button', { name: label + ' 중…' }).hasAttribute('disabled')).toBe(true);
    state.report = { ...state.report, stopped: !stopped };
    act(() => store.tables({ project: 'B', tables: ['goals'] }));
    const reverse = await screen.findByRole('button', { name: stopped ? '일시정지' : '시작' });
    expect(reverse.hasAttribute('disabled')).toBe(false);
    show(false);
    state.report = { ...state.report, stopped };
    act(() => store.tables({ project: 'B', tables: ['goals'] }));
    show(true);
    const external = await screen.findByRole('button', { name: label });
    expect(external.hasAttribute('disabled')).toBe(false);
    expect(screen.queryByRole('button', { name: label + ' 중…' })).toBeNull();
    expect(calls.filter(call => call.method === 'POST')).toHaveLength(1);
  });

  it('keeps old rows and scroll on refresh failure, retries, and ignores unrelated or hidden source events', async () => {
    const { state, store, calls, container } = mountCompare('/compare/report/G-12?project=B');
    await screen.findByRole('grid', { name: '비교 쌍 결과' });
    const scroll = container.querySelector('.table-scroll')!; scroll.scrollLeft = 80;
    const count = calls.length;
    act(() => store.tables({ project: 'A', tables: ['tasks'] })); expect(calls).toHaveLength(count);
    act(() => store.tables({ project: 'B', tables: ['events'] })); expect(calls).toHaveLength(count);
    state.read = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
    act(() => store.tables({ project: 'B', tables: ['usage'] }));
    expect((await screen.findByRole('alert')).textContent).toContain('read failed');
    expect(screen.getByRole('grid', { name: '비교 쌍 결과' })).toBeTruthy(); expect(scroll.scrollLeft).toBe(80);
    state.read = null;
    await userEvent.setup().click(screen.getByRole('button', { name: '다시 시도' }));
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    act(() => store.setVisible(false)); const hidden = calls.length;
    act(() => store.tables({ project: 'B', tables: ['tasks'] })); expect(calls).toHaveLength(hidden);
    act(() => store.setVisible(true)); await waitFor(() => expect(calls.length).toBeGreaterThan(hidden));
  });

  it('leaves failed goal control retryable without changing the observed execution state', async () => {
    const { state } = mountCompare('/compare/report/G-12?project=B'), user = userEvent.setup(); state.status = 500;
    await user.click(await screen.findByRole('button', { name: '시작' }));
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
    expect((await screen.findByRole('alert')).textContent).toContain('write refused');
    state.status = 200;
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('uses the project prefix from /api/projects (HeaderServices) for Goal and pair source labels in comparison reports', async () => {
    mountCompare('/compare/report/G-12?project=B', report(), [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'WM' }]);
    const pairs = await screen.findByRole('grid', { name: '비교 쌍 결과' });
    expect(await screen.findByRole('link', { name: 'WM-12' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'WM-12' }).getAttribute('href')).toBe('/goal/G-12?project=B');
    expect(within(pairs).getByRole('link', { name: /WM-9\/T-2/ }).getAttribute('href')).toBe('/task/G-9/T-2?source=B');
    expect(screen.queryByRole('link', { name: 'G-12' })).toBeNull();
  });

  it.each([
    ['owning foreign project', 'theora://compare/report/G-3', 'B', '/api/compare/report/G-3?project=B'],
    ['explicit project query', 'theora://compare/report/G-3?project=Other', 'A', '/api/compare/report/G-3?project=B'],
    ['owning foreign compare list', 'theora://compare', 'B', '/api/compare?project=B'],
  ])('loads the target project comparison when opened from markdown link (%s) while currentProject is A', async (_label, url, originProject, wantApiPath) => {
    const place = markdownPlace(url, { project: originProject, projects: [{ id: 'A', name: '본체', current: true }, { id: 'B', name: 'Other' }] });
    expect(place?.href).toBeTruthy();
    const { calls } = mountCompare(place!.href, { ...report(), id: 'G-3', goal: 'G-3', goal_seq: 3 });
    await waitFor(() => expect(calls.some(call => call.path === wantApiPath)).toBe(true));
    expect(calls.some(call => call.path.includes('project=A'))).toBe(false);
  });
});

it('sizes pair table columns by arm count, preserves Task/arm link targets across sort, and isolates page widths per arm configuration', async () => {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  const user = userEvent.setup();
  const storageWrites: string[] = [];
  const preferences = new TablePreferences({ getItem: () => null, setItem: key => { storageWrites.push(key); } });
  const baseReport = report();
  const twoArms = {
    ...baseReport,
    pairs: [
      baseReport.pairs[0],
      {
        pair: 2, source: 'G-3/T-1', source_title: 'Alpha second', source_seq: { goal: 3, task: 1 },
        arms: {
          a: { task: 'T-23', status: 'done' as const, finished: true, outcome: 'failed', grade: 'fail', grade_blocking: 1, attempt: 1, execution: 1, rounds: 2, tokens: 50, wall_min: 1 },
          b: { task: 'T-24', status: 'done' as const, finished: true, outcome: 'passed', grade: 'pass', grade_blocking: 0, attempt: 1, execution: 1, rounds: 1, tokens: 40, wall_min: 1 },
        },
      },
    ],
  };
  const threeArms = {
    ...twoArms,
    arms: [...twoArms.arms, { name: 'c', provider: 'xai' as const, model: 'third', implementer: { provider: 'xai' as const, model: 'third' } }],
  };

  const view = render(<TablePreferencesProvider preferences={preferences}><ReportTables data={twoArms} project="B" /></TablePreferencesProvider>);
  const pairsGrid = () => screen.getByRole('grid', { name: '비교 쌍 결과' });
  expect(within(pairsGrid()).getAllByRole('columnheader')).toHaveLength(2 + twoArms.arms.length);

  // Sort by Task (source) ascending: G-3/T-1 moves ahead of G-9/T-2, keeping each row's exact Task & arm hrefs.
  await user.click(within(pairsGrid()).getByRole('button', { name: 'Task' }));
  const sortedRows = within(pairsGrid()).getAllByRole('row').slice(1);
  expect(within(sortedRows[0]).getByRole('link', { name: /G-3\/T-1/ }).getAttribute('href')).toBe('/task/G-3/T-1?source=B');
  expect(within(sortedRows[0]).getByRole('link', { name: /fail \(1\)/ }).getAttribute('href')).toBe('/task/G-12/T-23?source=B');
  expect(within(sortedRows[1]).getByRole('link', { name: /G-9\/T-2/ }).getAttribute('href')).toBe('/task/G-9/T-2?source=B');
  expect(within(sortedRows[1]).getByRole('link', { name: /pass \(2\)/ }).getAttribute('href')).toBe('/task/G-12/T-21?source=B');

  // Resize the pair column in the 2-arm table (page memory only).
  const pairHandle = () => within(pairsGrid()).getByRole('slider', { name: /쌍 열 너비/ }) as HTMLInputElement;
  const beforeTwo = Number(pairHandle().value);
  act(() => { (document.activeElement as HTMLElement | null)?.blur(); pairHandle().focus(); });
  expect(document.activeElement).toBe(pairHandle());
  await user.keyboard('{Shift>}{ArrowRight}{/Shift}');
  const resizedTwo = Number(pairHandle().value);
  expect(resizedTwo).toBe(beforeTwo + 50);

  // Switch to 3-arm configuration: arm column count grows and page width stays independent of 2-arm width.
  view.rerender(<TablePreferencesProvider preferences={preferences}><ReportTables data={threeArms} project="B" /></TablePreferencesProvider>);
  expect(within(pairsGrid()).getAllByRole('columnheader')).toHaveLength(2 + threeArms.arms.length);
  expect(Number(pairHandle().value)).toBe(beforeTwo);

  // Returning to 2-arm configuration restores its page width without writing browser storage.
  view.rerender(<TablePreferencesProvider preferences={preferences}><ReportTables data={twoArms} project="B" /></TablePreferencesProvider>);
  expect(Number(pairHandle().value)).toBe(resizedTwo);
  expect(storageWrites).toHaveLength(0);
});
