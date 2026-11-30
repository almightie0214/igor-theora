import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import type { EngineState } from '../../data';
import { deferred } from '../../data/test-helpers';
import { Header } from '../../header/Header';
import { HeaderServices } from '../../header/HeaderServices';
import { Shell } from '../../shell/Shell';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { ProjectsScreen } from './ProjectsScreen';
import { harness, json, projects, snapshot } from './test-helpers';

const language = { langCode, languages, t };
beforeEach(() => applyLanguage({ ...language, t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) }));
afterEach(() => applyLanguage(language));
const alphaRow = () => screen.getByRole('link', { name: 'Alpha' }).closest('[role=row]') as HTMLElement;

it('keeps a single project menu and inline execution controls, navigates the keyboard menu and restores dialog focus', async () => {
  const user = userEvent.setup(), h = harness(); await h.show();
  const row = alphaRow(), trigger = within(row).getByRole('button', { name: '프로젝트 메뉴' });
  expect(within(row).getAllByRole('button').filter(button => ['menu', 'true'].includes(button.getAttribute('aria-haspopup') ?? ''))).toEqual([trigger]);
  expect(within(row).getByRole('button', { name: 'Alpha · 전체 시작' })).toBeTruthy();
  const beta = screen.getByRole('link', { name: 'Beta' }).closest('[role=row]') as HTMLElement;
  expect(within(beta).queryByRole('button', { name: /전체 시작/ })).toBeNull();
  await user.click(trigger);
  const rename = screen.getByRole('menuitem', { name: '이름 수정' });
  act(() => rename.focus());
  await user.keyboard('{End}'); expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: '제거' }));
  await user.keyboard('{Home}{Enter}');
  const dialog = screen.getByRole('dialog', { name: '이름 수정' });
  expect((within(dialog).getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('Alpha');
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(h.requests.filter(request => request.init.method === 'POST')).toEqual([]);
});

it('opens goals and overview, reads completed heads once per revision, preserves tabs and SSE input, and returns from history', async () => {
  const user = userEvent.setup(), h = harness(); await h.show();
  const opener = within(alphaRow()).getByRole('button', { name: 'Goal · 개요' });
  await user.click(opener);
  const goal = await screen.findByRole('link', { name: 'A-2 | Finished goal' });
  expect(goal.getAttribute('href')).toBe('/goal/ended?project=A');
  expect(screen.getByRole('link', { name: 'A-1 | Open goal' }).getAttribute('href')).toBe('/goal/open?project=A');
  expect(h.requests.filter(request => request.path.includes('finished=1')).map(request => request.path)).toEqual(['/api/project-board?finished=1&summary=1&project=A']);
  const summary = screen.getByRole('button', { name: 'Summary' });
  await user.click(summary); expect(summary.getAttribute('aria-expanded')).toBe('true');
  h.rows('A', { goals: [{ id: 'open', seq: 1, title: 'Changed goal', summary: 'Summary', status: 'open', done: 2, total: 3 }] });
  expect(screen.getByRole('button', { name: 'Summary' })).toBe(summary);
  expect(summary.getAttribute('aria-expanded')).toBe('true');
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(screen.getByText('/work/alpha/.theora/config/theora.json')).toBeTruthy();
  h.rows('A', { project: { id: 'A', branch: 'topic' } });
  expect(screen.getByText('topic')).toBeTruthy();
  await act(async () => { window.history.back(); });
  await waitFor(() => expect(screen.queryByRole('tab', { name: '개요' })).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(opener));
  await user.click(opener);
  expect(screen.getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');
  await user.click(screen.getByRole('tab', { name: '목표' }));
  expect(h.requests.filter(request => request.path.includes('finished=1'))).toHaveLength(1);
});

it('isolates failed completed-head reads, supports retry and revision invalidation without changing the selected project', async () => {
  const user = userEvent.setup(); let fail = true;
  const h = harness(async path => path.includes('finished=1') && fail ? json({ error: 'heads unavailable' }, 500) : undefined);
  await h.show(); await user.click(within(alphaRow()).getByRole('button', { name: 'Goal · 개요' }));
  const error = await screen.findByRole('alert'); expect(error.textContent).toContain('heads unavailable');
  expect(screen.getByRole('link', { name: 'A-1 | Open goal' })).toBeTruthy();
  fail = false; await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await screen.findByRole('link', { name: 'A-2 | Finished goal' });
  h.rows('A', { finished: { rev: '2', goals: 1, done: 2, total: 2 } });
  await waitFor(() => expect(h.requests.filter(request => request.path.includes('finished=1'))).toHaveLength(3));
  expect(screen.getByRole('link', { name: 'A-1 | Open goal' })).toBeTruthy();
});

it('starts a partially selected project with one source-scoped request and waits for SSE rather than repainting from the reply', async () => {
  const user = userEvent.setup(), reply = deferred<Response>();
  const h = harness(async path => path.startsWith('/execution') ? reply.promise : undefined);
  h.rows('A', { tasks: [{ id: 'selected', goal: 'open', status: 'running', execution: { selected: true, active: true } }] });
  await h.show(); const row = alphaRow();
  await user.click(within(row).getByRole('button', { name: 'Alpha · 전체 시작' }));
  const confirm = screen.getByRole('dialog', { name: '전체 시작' });
  expect(confirm.textContent).toContain('Alpha'); expect(confirm.textContent).not.toContain('Beta');
  await user.click(within(confirm).getByRole('button', { name: '시작' }));
  const posts = h.requests.filter(request => request.init.method === 'POST');
  expect(posts.map(request => [request.path, JSON.parse(String(request.init.body))])).toEqual([
    ['/execution?project=A', { project: 'A', scope: 'project', action: 'start', target: '', expected_generation: 1 }],
  ]);
  expect(within(row).getByRole('button', { name: /Alpha · 전체 시작/ }).getAttribute('aria-busy')).toBe('true');
  h.rows('A', { counts: { running: 2, pending: 1, ready: 3 } });
  await act(async () => reply.resolve(json({ project: 'A', accepted: true, generation: 2, control: { available: true, generation: 2 } })));
  expect(within(row).getByRole('button', { name: /Alpha · 전체 시작/ }).getAttribute('aria-busy')).toBe('true');
  h.rows('A', { execution: { available: true, generation: 2 }, tasks: [{ id: 'one', goal: 'open', execution: { selected: true } }] });
  await screen.findByRole('button', { name: 'Alpha · 전체 일시정지' });
  expect(h.requests.filter(request => request.init.method === 'POST')).toHaveLength(1);
});

it('keeps unreadable projects visible and blocks only destructive busy project menu entries', async () => {
  const user = userEvent.setup(), h = harness(undefined, [projects[0], { ...projects[1], error: 'database offline', busy: '실행 중' }]);
  await h.show();
  const row = screen.getByRole('link', { name: 'Beta' }).closest('[role=row]') as HTMLElement;
  expect(within(row).getByRole('alert').textContent).toBe('database offline');
  await user.click(within(row).getByRole('button', { name: '프로젝트 메뉴' }));
  expect(screen.getByRole('menuitem', { name: '이름 수정' }).getAttribute('aria-disabled')).not.toBe('true');
  expect(screen.getByRole('menuitem', { name: /디렉터리 바꾸기/ }).getAttribute('aria-disabled')).toBe('true');
  expect(screen.getByRole('menuitem', { name: /제거/ }).getAttribute('aria-disabled')).toBe('true');
});

it('keeps previous finished Goal summary visible during rev bursts without aborting the in-flight summary read', async () => {
  const user = userEvent.setup();
  const gates = [deferred<Response>(), deferred<Response>()];
  let reads = 0;
  const h = harness(async path => {
    if (!path.includes('finished=1')) return undefined;
    reads++;
    if (reads === 1) {
      return json({ goals: [{ id: 'ended', title: 'Finished goal', summary: 'Finished summary text', seq: 2, status: 'done', done: 2, total: 2 }] });
    }
    return gates[reads - 2].promise;
  });
  await h.show();
  await user.click(within(alphaRow()).getByRole('button', { name: 'Goal · 개요' }));
  const summary = await screen.findByRole('button', { name: 'Finished summary text' });
  const headCalls = () => h.requests.filter(request => request.path.includes('finished=1'));
  expect(headCalls()).toHaveLength(1);

  h.rows('A', { finished: { rev: '2', goals: 1, done: 2, total: 2 } });
  await waitFor(() => expect(headCalls()).toHaveLength(2));
  // Previous summary stays rendered while rev 2 is in flight, and rev 3 does not abort rev 2.
  expect(screen.getByRole('button', { name: 'Finished summary text' })).toBe(summary);
  h.rows('A', { finished: { rev: '3', goals: 1, done: 2, total: 2 } });
  expect(headCalls()).toHaveLength(2);
  expect(headCalls()[1].init.signal?.aborted).toBe(false);
  expect(screen.getByRole('button', { name: 'Finished summary text' })).toBe(summary);

  await act(async () => gates[0].resolve(json({
    goals: [{ id: 'ended', title: 'Finished goal', summary: 'Revised summary 2', seq: 2, status: 'done', done: 2, total: 2 }],
  })));
  expect(await screen.findByRole('button', { name: 'Revised summary 2' })).toBeTruthy();
  await waitFor(() => expect(headCalls()).toHaveLength(3));
  expect(headCalls()[2].path).toBe('/api/project-board?finished=1&summary=1&project=A');
  await act(async () => gates[1].resolve(json({
    goals: [{ id: 'ended', title: 'Finished goal', summary: 'Revised summary 3', seq: 2, status: 'done', done: 2, total: 2 }],
  })));
  expect(await screen.findByRole('button', { name: 'Revised summary 3' })).toBeTruthy();
  expect(headCalls()).toHaveLength(3);
});

it('shows aggregate project summary counts and updates them on rows and base changes', async () => {
  const h = harness(); await h.show();
  expect(screen.getByText('프로젝트 2 · Goal 4 · 실행 2 · 대기 10')).toBeTruthy();

  h.rows('B', {
    goals: [
      { id: 'open', seq: 1, title: 'Open goal', summary: 'Summary', status: 'open', done: 1, total: 3 },
      { id: 'extra', seq: 3, title: 'Extra open', status: 'open', done: 0, total: 1 },
    ],
    finished: { rev: '2', goals: 2, done: 4, total: 4 },
    counts: { running: 3, pending: 4, ready: 1 },
  });
  expect(screen.getByText('프로젝트 2 · Goal 6 · 실행 4 · 대기 10')).toBeTruthy();

  act(() => h.store.base({ sources: [{
    project: 'A', current: true, after: 2,
    snapshot: {
      project: projects[0],
      goals: [{ id: 'open', seq: 1, title: 'Open goal', status: 'open', done: 1, total: 3 }],
      finished: { rev: '3', goals: 4, done: 8, total: 8 },
      counts: { running: 0, pending: 1, ready: 0 },
    },
  }] }));
  expect(screen.getByText('프로젝트 2 · Goal 9 · 실행 3 · 대기 6')).toBeTruthy();
});

it('shows identical engine state across header, project table, and project detail header and hides engine toggle on error', async () => {
  const originalWidth = window.innerWidth;
  window.innerWidth = 1440; window.dispatchEvent(new Event('resize'));
  try {
    const user = userEvent.setup();
    window.history.replaceState(null, '', '/projects');
    const api = new ApiClient(async path => {
      if (path === '/api/projects') return json({ projects });
      if (path === '/api/design') return json({ chats: [] });
      if (path === '/api/quotas') return json([]);
      if (path.includes('/api/project-board')) return json({ goals: [] });
      return json({});
    });
    const store = new ConsoleStore(api);
    store.setVisible(true);
    store.base({ sources: projects.map((project, i) => ({ project: project.id, current: i === 0, after: 0, snapshot: snapshot(project) })) });
    render(<ConsoleDataProvider store={store}><ExecutionProvider><HeaderServices>
      <Shell header={<Header />}><ProjectsScreen /></Shell>
    </HeaderServices></ExecutionProvider></ConsoleDataProvider>);
    await screen.findByRole('link', { name: 'Alpha' });
    await user.click(within(alphaRow()).getByRole('button', { name: 'Goal · 개요' }));

    const ready = { stage: 'ready', head: 'candidate' };
    const cases: readonly [Partial<EngineState>, string][] = [
      [{ rebuild: undefined }, '엔진 실행 중'],
      [{ rebuild: ready }, '엔진 재시작 대기 중'],
      [{ rebuild: ready, restarting: true }, '엔진 재시작 중'],
      [{ rebuild: { stage: 'building' } }, '엔진 실행 중'],
      [{ rebuild: { stage: 'failed', head: 'abc', error: 'compile' } }, '엔진 실행 중'],
      [{ rebuild: ready, state: undefined, error: 'unreadable' }, '상태 확인 불가'],
      [{ rebuild: ready, state: 'stopped', restarting: true }, '엔진 꺼짐'],
      [{ rebuild: ready, state: 'stopped', parent_restart_required: true }, '엔진 꺼짐 · 엔진을 다시 켜야 합니다'],
    ];
    const baseEngine: EngineState = { state: 'running', restarting: false, parent_restart_required: false, error: '', projects: [{ path: projects[0].path, status: 'running' }] };
    const nav = screen.getByRole('navigation', { name: '탐색' });
    const tableRow = document.querySelector<HTMLElement>('a[href="/tasks?project=A"]')?.closest<HTMLElement>('[role=row]');
    expect(tableRow).toBeTruthy();
    for (const [patch, label] of cases) {
      const next: EngineState = { ...baseEngine, ...patch };
      act(() => store.rows({ source: 'A', engine: next }));
      const escaped = label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      const trigger = within(nav).getByRole('button', { name: new RegExp(`^${escaped}(?: · .+)?$`) });
      expect(trigger.textContent).toContain(label);
      expect(tableRow!.textContent).toContain(label);
      const detail = screen.getByRole('region', { name: 'Alpha' });
      expect(within(detail).getByText(label)).toBeTruthy();
      await user.click(trigger);
      await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
      const menu = document.getElementById(trigger.getAttribute('aria-controls')!)!;
      const hasToggle = within(menu).queryByRole('menuitem', { name: /엔진 켜기|엔진 끄기/ }) !== null;
      expect(hasToggle).toBe(!next.error);
      if (next.error) expect(within(menu).getAllByText('상태 확인 불가').length).toBeGreaterThan(0);
      await user.keyboard('{Escape}');
      await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('false'));
    }
  } finally {
    window.innerWidth = originalWidth; window.dispatchEvent(new Event('resize'));
  }
});
