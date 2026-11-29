import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { withNames } from './UsageScreen';
import { data, mountUsage, range } from './test-helpers';
import './charts/testData';

const user = () => userEvent.setup();
const settle = async () => { await act(async () => {}); };
async function choose(label: string, value: RegExp) {
  const u = user();
  const facets = within(screen.getByRole('group', { name: '상세 필터' }));
  if (!facets.queryByRole('button', { name: new RegExp(`^${label}( \\(\\d+\\))?$`) })) await u.click(screen.getByText('상세 필터', { exact: true }));
  await u.click(facets.getByRole('button', { name: new RegExp(`^${label}( \\(\\d+\\))?$`) }));
  const dialog = await screen.findByRole('dialog', { name: label });
  await u.click(within(dialog).getByRole('checkbox', { name: value }));
  await settle(); await u.keyboard('{Escape}');
}
async function grouping(label: string, option: string) {
  const u = user(); await u.click(screen.getAllByRole('button', { name: new RegExp(' ' + label + '$') }).find(button => button.getAttribute('aria-haspopup') === 'listbox')!);
  await u.click(await screen.findByRole('option', { name: option.replace(/\s+/g, ' ').trim() })); await settle();
}
afterEach(() => { window.history.replaceState({}, '', '/'); localStorage.clear(); });

it('opens both usage addresses with defaults, independent OR facets, AND dimensions, chips and grouping', async () => {
  const f = mountUsage('/usage-view'); await screen.findByText('응답 기록 기준', { exact: false });
  expect(f.latest().get('mode')).toBe('analysis'); expect(f.latest().get('project')).toBe('all');
  expect(f.latest().get('zone')).toBeTruthy(); expect(f.latest().get('by')).toBe('provider');
  await choose('프로젝트', /^A /); await choose('프로젝트', /^B /);
  expect(f.latest().getAll('project')).toEqual(['A', 'B']);
  await choose('프로바이더', /^Codex /); await choose('모델', /^m2 /);
  expect(f.latest().get('provider')).toBe('codex'); expect(f.latest().get('model')).toBe('m2');
  await grouping('집계 기준', '모델'); expect(f.latest().get('by')).toBe('model');
  expect(f.latest().getAll('project')).toEqual(['A', 'B']); expect(f.latest().get('provider')).toBe('codex');
  await user().click(screen.getByRole('button', { name: '모델: m2 · 조건 해제' }));
  expect(f.latest().has('model')).toBe(false);
  await choose('계정', /^미기록 /); expect(f.latest().get('account')).toBe('null');
  await choose('계정', /^all /); expect(f.latest().getAll('account')).toEqual(['null', 'all']);
  await choose('계정', /^미기록 /); expect(f.latest().getAll('account')).toEqual(['all']);
  await choose('계정', /^all /); expect(f.latest().has('account')).toBe(false);
  expect(f.calls.filter(call => call.init.method === 'POST').map(call => call.url.pathname)).toEqual(['/quota/refresh']);
});
it('keeps disappearing selections checked at zero, clears only filters and retains range/grouping', async () => {
  const f = mountUsage(); await settle(); await choose('프로바이더', /^Codex /);
  f.state.empty = true; await act(async () => f.store.tables({ project: 'B', tables: ['usage'] }));
  await screen.findByText('조건에 맞는 기록이 없습니다.');
  await user().click(screen.getByRole('button', { name: '프로바이더 (1)' }));
  const checkbox = screen.getByRole('checkbox', { name: 'Codex (0)' });
  expect((checkbox as HTMLInputElement).checked).toBe(true); await user().keyboard('{Escape}');
  await user().click(screen.getByRole('button', { name: '필터 지우기' })); await settle();
  expect(f.latest().has('provider')).toBe(false); expect(f.latest().get('project')).toBe('all');
  expect(f.latest().get('by')).toBe('model'); expect(f.latest().get('to')).toBe('2026-01-05T00:00:00Z');
});
it('selects charts without requests, explicitly narrows and restores periods, toggles rates and preserves raw windows', async () => {
  const f = mountUsage(); await settle(); const u = user();
  const mark = f.container.querySelector<SVGElement>('[data-usage-chart=tokens] [data-usage-pick]')!;
  const count = f.reads().length;
  fireEvent.click(mark); await settle(); expect(f.reads()).toHaveLength(count);
  await u.click(screen.getByRole('button', { name: '선택 조건으로 좁히기' })); await settle();
  expect(f.latest().get('to')).toBe('2026-01-02T00:00:00.000Z');
  await u.click(screen.getByRole('button', { name: '기간 되돌리기' })); await settle();
  expect(f.latest().get('to')).toBe('2026-01-05T00:00:00Z');
  const share = f.container.querySelector<SVGElement>('[data-usage-chart=share] [data-usage-pick]')!;
  share.focus(); await u.keyboard('{Enter}'); await settle();
  await u.click(screen.getByRole('button', { name: '선택 조건으로 좁히기' })); await settle();
  expect(f.latest().get('model')).toBe('m1');
  const beforeRate = f.reads().length;
  await u.click(screen.getByRole('button', { name: '캐시 히트', pressed: true })); expect(f.reads()).toHaveLength(beforeRate);
  expect(new URLSearchParams(location.search).getAll('hide')).toEqual(['hit']);
  await grouping('한도 창', 'account<&> ·  1주 · model<&> ');
  expect(f.latest().get('window_label')).toBe(' 1주 · model<&> ');
  const cycle = screen.getAllByRole('button', { name: /현재 주기/ })[0]; await u.click(cycle); await settle();
  expect(f.latest().get('to')).toBe('2026-01-04T00:00:00Z');
});
it('validates period drafts without HTTP and applies zone-aware presets only on explicit submit', async () => {
  const f = mountUsage(); await settle(); const u = user();
  await grouping('기간', '직접 지정');
  const zone = screen.getByRole('textbox', { name: '시간대' });
  fireEvent.change(zone, { target: { value: 'bad/zone' } });
  const count = f.reads().length; await u.click(screen.getByRole('button', { name: '적용' }));
  expect(screen.getByRole('alert').textContent).toContain('기간을 확인'); expect(f.reads()).toHaveLength(count);
  fireEvent.change(zone, { target: { value: 'America/New_York' } });
  await grouping('기간', '오늘'); await u.click(screen.getByRole('button', { name: '적용' })); await settle();
  expect(f.latest().get('zone')).toBe('America/New_York');
  expect(new Intl.DateTimeFormat('en', { timeZone: 'America/New_York', hour: 'numeric', hourCycle: 'h23' }).format(new Date(f.latest().get('from')!))).toBe('00');
});
it('preserves DOM, drafts, focus, selection, open reads, sorting and scroll across relevant SSE and history', async () => {
  const f = mountUsage(); await settle(); const u = user();
  const grid = within(screen.getByRole('grid', { name: '상세 사용량' }));
  await u.click(grid.getByRole('button', { name: '모델' })); await u.click(grid.getByRole('button', { name: '모델' }));
  expect(grid.getAllByRole('rowheader').map(node => node.textContent)).toEqual(['m2', 'm1']);
  await grouping('기간', '직접 지정');
  const zone = screen.getByRole('textbox', { name: '시간대' }) as HTMLInputElement;
  fireEvent.change(zone, { target: { value: 'draft zone' } }); zone.focus(); zone.setSelectionRange(2, 5);
  const scroll = f.container.querySelector<HTMLElement>('.shell-screen')!; scroll.scrollTop = 322;
  const table = f.container.querySelector<HTMLElement>('.table-scroll')!; table.scrollLeft = 77;
  const detail = f.container.querySelector<HTMLDetailsElement>('.usage-read')!; detail.open = true;
  const before = f.reads().length;
  await act(async () => f.store.rows({ source: 'A', judge: { name: 'Jev', url: 'https://typesafe.invalid', status: '한도 도달', pc_month_cost: '$5.1000', cap: '$5', percent: 100,
    today: { requests: 1, input: 1, output: 1, cost: '$1' }, month: { requests: 2, input: 2, output: 2, cost: '$2' }, all: { requests: 3, input: 3, output: 3, cost: '$3' } } }));
  expect(f.reads()).toHaveLength(before); expect(screen.getByText(/PC 전체.*\$5.1000/)).toBeTruthy();
  for (const tables of [['usage.pc'], ['task_edges'], ['usage'], ['quotas'], ['quota_observations'], ['login'], ['projects']]) {
    const previous = f.reads().length;
    await act(async () => f.store.tables({ project: 'B', tables }));
    expect(f.reads().length).toBe(previous + (['usage.pc', 'task_edges'].includes(tables[0]) ? 0 : 1));
    expect(screen.getByRole('textbox', { name: '시간대' })).toBe(zone); expect(zone.value).toBe('draft zone');
    expect(document.activeElement).toBe(zone); expect(zone.selectionStart).toBe(2); expect(zone.selectionEnd).toBe(5);
    expect(scroll.scrollTop).toBe(322); expect(table.scrollLeft).toBe(77); expect(detail.open).toBe(true);
    expect(grid.getAllByRole('rowheader').map(node => node.textContent)).toEqual(['m2', 'm1']);
  }
  await u.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ }));
  await act(async () => window.history.back()); await screen.findByRole('textbox', { name: '시간대' });
  expect(zone.value).toBe('draft zone'); expect(scroll.scrollTop).toBe(322); expect(table.scrollLeft).toBe(77);
  expect(grid.getAllByRole('rowheader').map(node => node.textContent)).toEqual(['m2', 'm1']);
});
it('revokes old query/visibility ownership, coalesces invalidations and retains same-query data on failure', async () => {
  const f = mountUsage(); await settle();
  const first = deferred<Response>(); f.state.reply = first.promise;
  await act(async () => f.store.tables({ project: 'A', tables: ['usage'] }));
  const held = f.reads().at(-1)!;
  await act(async () => { f.store.tables({ project: 'B', tables: ['usage'] }); f.store.tables({ project: 'A', tables: ['quotas'] }); });
  const before = f.reads().length; f.state.reply = null;
  await act(async () => first.resolve(Response.json(data(held.url.searchParams))));
  expect(f.reads()).toHaveLength(before + 1);
  f.state.status = 500; await act(async () => f.store.tables({ project: 'A', tables: ['usage'] }));
  expect(screen.getByRole('alert').textContent).toContain('analysis failed'); expect(f.container.querySelector('.usage-summary')).not.toBeNull();
  f.state.status = 200; await user().click(screen.getByRole('button', { name: '다시 시도' })); await settle(); expect(screen.queryByRole('alert')).toBeNull();
  const tableScroll = f.container.querySelector<HTMLElement>('.table-scroll')!; tableScroll.scrollLeft = 77;
  const old = deferred<Response>(); f.state.reply = old.promise;
  await grouping('집계 기준', 'Goal'); const stale = f.reads().at(-1)!;
  expect(screen.queryByRole('region', { name: '사용량' })).toBeNull();
  expect(tableScroll.scrollLeft).toBe(77);
  f.state.reply = null; await grouping('집계 기준', '역할');
  expect(stale.init.signal?.aborted).toBe(true);
  expect(f.container.querySelector<HTMLElement>('.table-scroll')!.scrollLeft).toBe(77);
  await act(async () => old.resolve(Response.json(data(stale.url.searchParams)))); expect(f.latest().get('by')).toBe('stage');
  await act(async () => f.store.setVisible(false)); const hidden = f.reads().length;
  await act(async () => f.store.tables({ project: 'B', tables: ['usage'] })); expect(f.reads()).toHaveLength(hidden);
  await act(async () => f.store.setVisible(true)); expect(f.reads()).toHaveLength(hidden + 1);
  await act(async () => { window.history.pushState({}, '', '/usage?' + range + '&pick=bad&period_before=bad'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await settle(); expect(screen.queryByRole('button', { name: '기간 되돌리기' })).toBeNull();
  await waitFor(() => expect(screen.queryByText('조회 중')).toBeNull());
});
it('uses project prefixes for Goal and Task labels in usage analysis from sources and /api/projects (HeaderServices) fallback', async () => {
  const named = withNames({
    ...data(new URLSearchParams(range)),
    sources: [{ id: 'A', name: 'Work', prefix: 'WM' }, { id: 'B', name: 'App', prefix: 'AW' }],
    goals: { 'A/g1': { seq: 1, title: 'First' }, 'B/g2': { seq: 2, title: 'Second' } },
    tasks: { 'A/g1/t1': { seq: 3, title: 'Fix' } },
  });
  expect(named.names?.get(JSON.stringify(['goal', 'A/g1']))).toBe('Work · WM-1 First');
  expect(named.names?.get(JSON.stringify(['goal', 'B/g2']))).toBe('App · AW-2 Second');
  expect(named.names?.get(JSON.stringify(['task', 'A/g1/t1']))).toBe('Work · WM-1 First / T-3 Fix');

  // Even when /api/usage omits sources, UsageScreen resolves prefixes from /api/projects via HeaderServices.
  const f = mountUsage('/usage?from=2026-01-01T00%3A00%3A00Z&to=2026-01-05T00%3A00%3A00Z&zone=UTC&by=goal&bucket=day&project=all');
  await settle();
  const baseGoal = data(new URLSearchParams(range));
  f.state.projects = [{ id: 'A', name: 'Alpha', prefix: 'WM' }, { id: 'B', name: 'Beta', prefix: 'AW' }];
  f.state.reply = Promise.resolve(Response.json({
    ...baseGoal, by: 'goal', sources: undefined,
    rows: [{ ...baseGoal.rows![0], key: 'A/g1' }],
    goals: { 'A/g1': { seq: 1, title: 'Alpha Goal' } },
  }));
  await act(async () => {
    f.store.tables({ project: 'A', tables: ['projects', 'usage'] });
  });
  const grid = within(await screen.findByRole('grid', { name: '상세 사용량' }));
  expect(await grid.findByText('Alpha · WM-1 Alpha Goal')).toBeTruthy();
  expect(grid.queryByText(/G-1/)).toBeNull();
});

it('remembers scroll, open details and expanded reads per usage address across back and forward navigation', async () => {
  const f = mountUsage(); await settle(); const u = user();
  const shell = f.container.querySelector<HTMLElement>('.shell-screen')!;
  const tableA = f.container.querySelector<HTMLElement>('.table-scroll')!;
  const summaryRead = () => f.container.querySelector<HTMLDetailsElement>('details[data-usage-details="summary:input"]')!;
  const outputRead = () => f.container.querySelector<HTMLDetailsElement>('details[data-usage-details="summary:output"]')!;
  shell.scrollTop = 240; fireEvent.scroll(shell);
  tableA.scrollLeft = 64; fireEvent.scroll(tableA);
  summaryRead().open = true; fireEvent(summaryRead(), new Event('toggle'));
  await u.click(within(screen.getByRole('grid', { name: '상세 사용량' })).getByRole('button', { name: 'm1' }));
  expect(within(screen.getByRole('grid', { name: '상세 사용량' })).getByRole('button', { name: 'm1' }).getAttribute('aria-expanded')).toBe('true');

  // Move to another usage address and change scroll/disclosures there.
  await grouping('집계 기준', '프로바이더');
  shell.scrollTop = 40; fireEvent.scroll(shell);
  summaryRead().open = false; fireEvent(summaryRead(), new Event('toggle'));
  outputRead().open = true; fireEvent(outputRead(), new Event('toggle'));

  // Leave usage completely, then return via Back to B, Back to A, and Forward to B.
  await u.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ }));
  await screen.findByRole('heading', { name: 'Tasks' });
  await act(async () => { window.history.back(); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(shell.scrollTop).toBe(40));
  expect(summaryRead().open).toBe(false);
  expect(outputRead().open).toBe(true);

  await act(async () => { window.history.back(); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(shell.scrollTop).toBe(240));
  expect(f.container.querySelector<HTMLElement>('.table-scroll')!.scrollLeft).toBe(64);
  expect(summaryRead().open).toBe(true);
  expect(outputRead().open).toBe(false);
  expect(within(screen.getByRole('grid', { name: '상세 사용량' })).getByRole('button', { name: 'm1' }).getAttribute('aria-expanded')).toBe('true');

  await act(async () => { window.history.forward(); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(shell.scrollTop).toBe(40));
  expect(summaryRead().open).toBe(false);
  expect(outputRead().open).toBe(true);
});

it('preserves a saved usage place while passing through an unsettled read and after returning from another screen on the same apiQuery', async () => {
  const f = mountUsage(); await settle(); const u = user();
  const shell = f.container.querySelector<HTMLElement>('.shell-screen')!;
  const summaryRead = () => f.container.querySelector<HTMLDetailsElement>('details[data-usage-details="summary:input"]')!;
  const outputRead = () => f.container.querySelector<HTMLDetailsElement>('details[data-usage-details="summary:output"]')!;
  const urlA = window.location.pathname + window.location.search;
  shell.scrollTop = 240; fireEvent.scroll(shell);
  f.container.querySelector<HTMLElement>('.table-scroll')!.scrollLeft = 64;
  fireEvent.scroll(f.container.querySelector<HTMLElement>('.table-scroll')!);
  summaryRead().open = true; fireEvent(summaryRead(), new Event('toggle'));

  // Path 1: navigate to B (different apiQuery), then pass through A while A's read is still pending.
  await grouping('집계 기준', '프로바이더');
  shell.scrollTop = 40; fireEvent.scroll(shell);
  summaryRead().open = false; fireEvent(summaryRead(), new Event('toggle'));
  outputRead().open = true; fireEvent(outputRead(), new Event('toggle'));

  const held = deferred<Response>();
  f.state.reply = held.promise;
  await act(async () => { window.history.back(); window.dispatchEvent(new PopStateEvent('popstate')); });
  // A's response has not arrived yet: scroll, Activity hide cleanup, and move must not overwrite A's saved place.
  shell.scrollTop = 15; fireEvent.scroll(shell);
  await u.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ }));
  await screen.findByRole('heading', { name: 'Tasks' });
  await act(async () => { window.history.back(); window.dispatchEvent(new PopStateEvent('popstate')); });
  await grouping('집계 기준', '역할');
  f.state.reply = null;
  await act(async () => held.resolve(Response.json(data(new URLSearchParams(urlA.split('?')[1])))));
  await act(async () => { window.history.pushState({}, '', urlA); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(shell.scrollTop).toBe(240));
  expect(f.container.querySelector<HTMLElement>('.table-scroll')!.scrollLeft).toBe(64);
  expect(summaryRead().open).toBe(true);
  expect(outputRead().open).toBe(false);

  // Path 2: move to a same-apiQuery address (toggle rate), leave to Tasks, then return directly to A.
  const readsBeforeRate = f.reads().length;
  await u.click(screen.getByRole('button', { name: '캐시 히트', pressed: true }));
  expect(f.reads()).toHaveLength(readsBeforeRate);
  shell.scrollTop = 40; fireEvent.scroll(shell);
  f.container.querySelector<HTMLElement>('.table-scroll')!.scrollLeft = 12;
  fireEvent.scroll(f.container.querySelector<HTMLElement>('.table-scroll')!);
  summaryRead().open = false; fireEvent(summaryRead(), new Event('toggle'));
  outputRead().open = true; fireEvent(outputRead(), new Event('toggle'));

  await u.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ }));
  await screen.findByRole('heading', { name: 'Tasks' });
  await act(async () => { window.history.pushState({}, '', urlA); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(shell.scrollTop).toBe(240));
  expect(f.container.querySelector<HTMLElement>('.table-scroll')!.scrollLeft).toBe(64);
  expect(summaryRead().open).toBe(true);
  expect(outputRead().open).toBe(false);
});

it('preserves in-progress detail table resize width, horizontal scroll and active drag across SSE usage refreshes', async () => {
  const f = mountUsage();
  const grid = await screen.findByRole('grid', { name: '상세 사용량' });
  const scroller = grid.closest<HTMLElement>('.table-scroll')!;
  scroller.scrollLeft = 64;
  const handle = () => within(grid).getByRole('slider', { name: /모델 열 너비/ }) as HTMLInputElement;
  const resizer = handle().parentElement!;
  const before = Number(handle().value);
  const pointer = (type: string, target: Document | Element, x: number) => {
    const event = new PointerEvent(type, { pointerId: 7, pointerType: 'mouse', button: 0, bubbles: true, clientX: x });
    Object.defineProperties(event, { pageX: { value: x }, pageY: { value: 0 } });
    fireEvent(target, event);
  };
  pointer('pointerdown', resizer, 120);
  pointer('pointermove', document, 170);
  expect(Number(handle().value)).toBe(before + 50);

  const beforeReads = f.reads().length;
  const refreshed = deferred<Response>();
  f.state.reply = refreshed.promise;
  await act(async () => f.store.tables({ project: 'A', tables: ['usage'] }));
  expect(f.reads().length).toBe(beforeReads + 1);
  const baseData = data(f.latest());
  const updated = { ...baseData, rows: [...baseData.rows!, { ...baseData.rows![0], key: 'm3' }] };
  f.state.reply = null;
  await act(async () => refreshed.resolve(Response.json(updated)));
  await settle();
  expect(within(grid).getByText('m3')).toBeTruthy();

  expect(Number(handle().value)).toBe(before + 50);
  expect(scroller.scrollLeft).toBe(64);
  expect(resizer.isConnected).toBe(true);
  // Active drag still responds to subsequent pointermove and commits on pointerup.
  pointer('pointermove', document, 190);
  expect(Number(handle().value)).toBe(before + 70);
  pointer('pointerup', document, 190);
  expect(Number(handle().value)).toBe(before + 70);
  expect(scroller.scrollLeft).toBe(64);
});
