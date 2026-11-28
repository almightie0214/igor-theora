import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, beforeEach, expect, it } from 'vitest';
import { Document as DOMDocument } from 'happy-dom';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { first, group, mount as mountHistory, second, Server } from './test-helpers';
import type { Task } from './types';

const documentConstructor = window.Document;
const rectDescriptor = Object.getOwnPropertyDescriptor(HTMLDivElement.prototype, 'getBoundingClientRect');
const readRect = HTMLDivElement.prototype.getBoundingClientRect;
const widths = new WeakMap<Element, number>();
let activeWidth: number | undefined;

beforeAll(() => {
  Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument });
  Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', {
    configurable: true,
    value: function (this: HTMLDivElement) {
      if (!this.matches('.shell-panels')) return readRect.call(this);
      const root = this.closest('body > *');
      const width = (root ? widths.get(root) : undefined) ?? activeWidth;
      if (width === undefined) return readRect.call(this);
      if (root) widths.set(root, width);
      return DOMRect.fromRect({ width, height: 900 });
    },
  });
});
afterAll(() => {
  Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor });
  if (rectDescriptor) Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', rectDescriptor);
  else Reflect.deleteProperty(HTMLDivElement.prototype, 'getBoundingClientRect');
});

const language = { langCode, languages, t };
beforeEach(() => {
  activeWidth = 1400;
  applyLanguage({ ...language, langCode: 'ko', t: (id, ...args) =>
    id.replace(/\{(\d+)\}/g, (_, index) => String(args[Number(index)] ?? '')) });
});
afterEach(() => {
  activeWidth = undefined;
  applyLanguage(language);
  localStorage.clear();
  window.history.replaceState(null, '', '/');
});

function mount(url = '/done', server = new Server(), width = 1400) {
  activeWidth = width;
  const view = mountHistory(url, server);
  widths.set(view.container, width);
  return view;
}

const taskRow = (title: string) => within(screen.getByRole('grid', { name: '작업 이력' })).getByText(title, { exact: true }).closest('tr')!;

it('toggles foreign done rows beside the list, keeps Goal-tab button open-only, and restores row focus and scroll on close/back/forward', async () => {
  const user = userEvent.setup();
  const foreignTask: Task = {
    project: 'B', goal: 'G-2', goal_seq: 2, goal_title: 'Beta Goal', id: 'T-1', seq: 1,
    title: 'Beta Task', status: 'done', attempt: 0, merged_commit: '0123456789abcdef',
    updated_at: second.updated_at,
  };
  const server = new Server();
  server.data = { ...server.data, rows: [first, foreignTask], total: 52 };
  const f = mount('/done?project=A&q=keep&view=tasks&page=2', server);
  const grid = await screen.findByRole('grid', { name: '작업 이력' });
  const list = grid.closest<HTMLElement>('.shell-panel-list')!;
  const tableScroll = grid.closest<HTMLElement>('.table-scroll')!;
  list.scrollTop = 145;
  tableScroll.scrollLeft = 77;

  const row = taskRow('Beta Task');
  await user.click(row);
  const detail = await screen.findByRole('region', { name: 'Task 상세' });
  await within(detail).findByRole('heading', { name: 'Beta Task' });
  expect(screen.getByRole('grid', { name: '작업 이력' })).toBe(grid);
  expect(row.getAttribute('aria-selected')).toBe('true');
  const openParams = new URLSearchParams(location.search);
  expect(openParams.get('project')).toBe('A');
  expect(openParams.get('source')).toBe('B');
  expect(openParams.get('from')).toBe('done');
  expect(openParams.get('page')).toBe('2');
  expect(openParams.get('q')).toBe('keep');

  // Same Task button inside the Goal tab only opens (never closes).
  await user.click(within(detail).getByRole('tab', { name: 'Goal' }));
  const goalTaskBtn = await within(detail).findByRole('button', { name: /T-1 \| Beta Task/ });
  await user.click(goalTaskBtn);
  expect(screen.getByRole('region', { name: 'Task 상세' })).toBeTruthy();
  expect(location.pathname).toBe('/task/G-2/T-1');

  // Re-clicking the selected done row closes to the same page/search/project and restores focus and scroll.
  await user.click(row);
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  expect(location.pathname).toBe('/done');
  expect(new URLSearchParams(location.search).get('page')).toBe('2');
  expect(new URLSearchParams(location.search).get('q')).toBe('keep');
  expect(new URLSearchParams(location.search).get('project')).toBe('A');
  expect(row.getAttribute('aria-selected')).toBe('false');
  expect(document.activeElement).toBe(row);
  expect(list.scrollTop).toBe(145);
  expect(tableScroll.scrollLeft).toBe(77);

  // Clicking another row switches detail; back/forward toggles detail while preserving the list DOM.
  await user.click(row);
  await screen.findByRole('region', { name: 'Task 상세' });
  await user.click(taskRow('Implementation'));
  await within(screen.getByRole('region', { name: 'Task 상세' })).findByRole('heading', { name: 'Implementation' });
  expect(taskRow('Implementation').getAttribute('aria-selected')).toBe('true');
  expect(row.getAttribute('aria-selected')).toBe('false');

  await act(async () => { window.history.back(); });
  await within(screen.getByRole('region', { name: 'Task 상세' })).findByRole('heading', { name: 'Beta Task' });
  await act(async () => { window.history.back(); });
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  expect(screen.getByRole('grid', { name: '작업 이력' })).toBe(grid);
  await act(async () => { window.history.forward(); });
  await within(await screen.findByRole('region', { name: 'Task 상세' })).findByRole('heading', { name: 'Beta Task' });
  expect(screen.getByRole('grid', { name: '작업 이력' })).toBe(grid);
  f.unmount();
});

it.each(['tasks', 'goals'] as const)('keeps direct off-page detail, source, full list URL, expand/close and view history for view=%s', async view => {
  const user = userEvent.setup();
  const offPage: Task = {
    project: 'B', goal: 'G-9', goal_seq: 9, goal_title: 'Off-Page Goal', id: 'T-10', seq: 1,
    title: 'Off-Page Task', status: 'done', attempt: 0, merged_commit: '0123456789abcdef',
    updated_at: second.updated_at,
  };
  const server = new Server();
  server.taskDetails.set('B/G-9/T-10', offPage);
  server.data = { ...server.data, total: 52 };
  const direct = `/task/G-9/T-10?source=B&from=done&project=A&q=keep&view=${view}&page=2&sort=attempt&dir=asc`;
  const f = mount(direct, server);

  const grid = await screen.findByRole('grid', { name: '작업 이력' });
  const detail = await screen.findByRole('region', { name: 'Task 상세' });
  await within(detail).findByRole('heading', { name: 'Off-Page Task' });
  expect(detail.textContent).toContain('Commit 0123456789ab');
  expect(server.query().get('project')).toBe('A');
  expect(server.query().get('q')).toBe('keep');
  expect(server.query().get('view')).toBe(view);
  expect(server.query().get('page')).toBe('2');

  await user.click(within(detail).getByRole('button', { name: '확대' }));
  expect(grid.closest('[inert]')).toBeTruthy();
  expect(detail.textContent).toContain('Commit 0123456789ab');

  await user.click(within(detail).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  expect(location.pathname).toBe('/done');
  const returned = new URLSearchParams(location.search);
  expect(returned.get('project')).toBe('A');
  expect(returned.get('q')).toBe('keep');
  expect(returned.get('view')).toBe(view);
  expect(returned.get('page')).toBe('2');
  for (const stripped of ['source', 'from', 'sort', 'dir']) expect(returned.has(stripped)).toBe(false);
  f.unmount();
});

it('auto-expands the addressed Goal once on direct view=goals detail, keeps manual collapse across SSE, and handles view back/forward/unknown', async () => {
  const user = userEvent.setup();
  const server = new Server();
  const betaTask: Task = {
    project: 'B', goal: 'G-2', goal_seq: 2, goal_title: 'Beta Goal', id: 'T-10', seq: 1,
    title: 'Beta Direct Task', status: 'done', attempt: 1, merged_commit: 'abcdef1234567890',
    updated_at: second.updated_at,
  };
  server.data = { ...server.data, rows: [betaTask], groups: [group(betaTask)], total: 1 };
  const f = mount('/task/G-2/T-10?source=B&from=done&project=B&q=keep&view=goals&sort=goal&dir=asc&page=1', server);

  const detail = await screen.findByRole('region', { name: 'Task 상세' });
  await within(detail).findByRole('heading', { name: 'Beta Direct Task' });
  const toggle = within(taskRow('Beta Goal')).getByRole('button', { name: /BE-2 \| Beta Goal/ });
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  expect(taskRow('Beta Direct Task').getAttribute('aria-selected')).toBe('true');

  // Manually collapsing the Goal keeps detail open and stays collapsed across SSE refreshes.
  await user.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(screen.getByRole('region', { name: 'Task 상세' })).toBeTruthy();
  act(() => f.store.tables({ project: 'B', tables: ['tasks'] }));
  await waitFor(() => expect(server.reads().length).toBeGreaterThanOrEqual(2));
  expect(toggle.getAttribute('aria-expanded')).toBe('false');

  // Close, switch views with back/forward, and verify view=unknown falls back to Goal별.
  await user.click(within(detail).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  await user.click(screen.getByRole('radio', { name: 'Task별' }));
  await waitFor(() => expect(new URLSearchParams(location.search).get('view')).toBe('tasks'));
  await act(async () => { window.history.back(); });
  await waitFor(() => expect(screen.getByRole<HTMLInputElement>('radio', { name: 'Goal별' }).checked).toBe(true));
  await act(async () => { window.history.forward(); });
  await waitFor(() => expect(screen.getByRole<HTMLInputElement>('radio', { name: 'Task별' }).checked).toBe(true));

  await act(async () => { history.pushState({}, '', '/done?view=unknown'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(screen.getByRole<HTMLInputElement>('radio', { name: 'Goal별' }).checked).toBe(true));
  expect(server.query().get('view')).toBe('goals');
  f.unmount();
});

it('covers the history list in narrow overlay mode and restores row focus and scroll on Back button', async () => {
  const user = userEvent.setup();
  const f = mount('/done?view=tasks', new Server(), 600);
  const grid = await screen.findByRole('grid', { name: '작업 이력' });
  const list = grid.closest<HTMLElement>('.shell-panel-list')!;
  const tableScroll = grid.closest<HTMLElement>('.table-scroll')!;
  list.scrollTop = 120;
  tableScroll.scrollLeft = 64;

  const row = taskRow('Implementation');
  await user.click(row);
  const detail = await screen.findByRole('region', { name: 'Task 상세' });
  expect(grid.closest('[inert]')).toBeTruthy();
  await user.click(within(detail).getByRole('button', { name: '뒤로' }));
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  expect(grid.closest('[inert]')).toBeNull();
  expect(document.activeElement).toBe(row);
  expect(list.scrollTop).toBe(120);
  expect(tableScroll.scrollLeft).toBe(64);
  f.unmount();
});
