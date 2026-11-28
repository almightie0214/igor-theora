import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { deferred } from '../../data/test-helpers';
import { gitInspect, harness, json, projects } from './test-helpers';
import type { Inspect } from './model';

const language = { langCode, languages, t };
beforeEach(() => applyLanguage({ ...language, t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) }));
afterEach(() => applyLanguage(language));
const value = (name: string) => (screen.getByRole('textbox', { name }) as HTMLInputElement).value;
const posts = (h: ReturnType<typeof harness>) => h.requests.filter(request => request.init.method === 'POST');
async function openAction(user: ReturnType<typeof userEvent.setup>, label: string) {
  const row = screen.getByRole('link', { name: 'Alpha' }).closest('[role=row]') as HTMLElement;
  await user.click(within(row).getByRole('button', { name: '프로젝트 메뉴' }));
  await user.click(screen.getByRole('menuitem', { name: label }));
  return screen.getByRole('dialog', { name: label });
}

it.each([
  ['이름 수정', '이름', ' New name ', '/project/rename', { name: 'Alpha', new_name: 'New name' }],
  ['Goal 접두 수정', 'Goal 접두', 'ABC', '/project/prefix', { name: 'Alpha', prefix: 'ABC' }],
  ['디렉터리 바꾸기', '경로', '/work/new', '/project/path', { name: 'Alpha', path: '/work/new' }],
] as const)('submits %s once, preserves failed drafts and focus through SSE, and retries the same API contract', async (label, field, text, endpoint, body) => {
  const user = userEvent.setup(), reply = deferred<Response>(); let next = reply.promise;
  const h = harness(async path => path === endpoint ? next : undefined); await h.show();
  const dialog = await openAction(user, label), input = screen.getByRole('textbox', { name: field });
  await user.clear(input); await user.type(input, text);
  h.rows('A', { project: { id: 'A', name: 'Server name' } });
  expect(value(field)).toBe(text); expect(document.activeElement).toBe(input);
  fireEvent.keyDown(input, { key: 'Enter', isComposing: true }); expect(posts(h)).toHaveLength(0);
  await user.click(within(dialog).getByRole('button', { name: '저장' }));
  expect((input as HTMLInputElement).disabled).toBe(true);
  fireEvent.submit(dialog.querySelector('form')!);
  expect(posts(h).map(request => [request.path, JSON.parse(String(request.init.body))])).toEqual([[endpoint, body]]);
  await act(async () => reply.resolve(json({ error: 'save refused' }, 409)));
  expect((await screen.findByRole('alert')).textContent).toContain('save refused');
  expect(value(field)).toBe(text); expect((input as HTMLInputElement).disabled).toBe(false);
  next = Promise.resolve(json({ output: 'saved' }));
  await user.click(within(dialog).getByRole('button', { name: '저장' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: label })).toBeNull());
  expect(posts(h)).toHaveLength(2);
  expect(screen.getByText('saved')).toBeTruthy();
});

it('updates row and panel names from the registry after rename and sends that name on the next edit despite an old snapshot', async () => {
  const user = userEvent.setup(); let registry = [...projects];
  const h = harness(async (path, init) => {
    if (path === '/api/projects') return json({ projects: registry });
    if (path === '/project/rename') {
      const body = JSON.parse(String(init.body));
      registry = registry.map(project => project.name === body.name ? { ...project, name: body.new_name } : project);
      return json({ output: 'renamed' });
    }
    if (path === '/project/prefix') return json({});
  });
  await h.show();
  const dialog = await openAction(user, '이름 수정');
  await user.clear(within(dialog).getByRole('textbox', { name: '이름' }));
  await user.type(within(dialog).getByRole('textbox', { name: '이름' }), 'New name');
  await user.click(within(dialog).getByRole('button', { name: '저장' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '이름 수정' })).toBeNull());
  expect(screen.getByRole('link', { name: 'Alpha' })).toBeTruthy();
  act(() => h.store.tables({ project: 'A', tables: ['projects'] }));
  const link = await screen.findByRole('link', { name: 'New name' });
  expect(h.store.getSnapshot().sources.A.project?.name).toBe('Alpha');
  h.rows('A', { project: { id: 'A', name: 'Alpha', branch: 'updated-branch' } });
  expect(screen.getByRole('link', { name: 'New name' })).toBe(link);
  const row = link.closest('[role=row]') as HTMLElement;
  await user.click(within(row).getByRole('button', { name: 'Goal · 개요' }));
  expect(screen.getByRole('heading', { level: 2, name: 'New name' })).toBeTruthy();
  await user.click(screen.getByRole('tab', { name: '개요' }));
  expect(screen.getByText('updated-branch')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  await user.click(within(row).getByRole('button', { name: '프로젝트 메뉴' }));
  await user.click(screen.getByRole('menuitem', { name: 'Goal 접두 수정' }));
  const prefix = screen.getByRole('dialog', { name: 'Goal 접두 수정' });
  await user.clear(within(prefix).getByRole('textbox', { name: 'Goal 접두' }));
  await user.type(within(prefix).getByRole('textbox', { name: 'Goal 접두' }), 'NEW');
  await user.click(within(prefix).getByRole('button', { name: '저장' }));
  expect(posts(h).map(request => [request.path, JSON.parse(String(request.init.body))])).toEqual([
    ['/project/rename', { name: 'Alpha', new_name: 'New name' }], ['/project/prefix', { name: 'New name', prefix: 'NEW' }],
  ]);
  expect(h.requests.filter(request => request.path === '/api/projects')).toHaveLength(2);
});

it('confirms removal with name and running count, preserves failures and aborts a cancelled write without applying its late reply', async () => {
  const user = userEvent.setup(), reply = deferred<Response>();
  const h = harness(async path => path === '/project/remove' ? reply.promise : undefined); await h.show();
  const dialog = await openAction(user, '제거');
  expect(dialog.textContent).toContain('Alpha'); expect(dialog.textContent).toContain('실행 중 Task 1개');
  expect(dialog.textContent).toContain('목록에서만 뺍니다. 폴더와 기록은 남습니다.');
  await user.click(within(dialog).getByRole('button', { name: '제거' }));
  expect(JSON.parse(String(posts(h)[0].init.body))).toEqual({ name: 'Alpha' });
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(posts(h)[0].init.signal?.aborted).toBe(true);
  await act(async () => reply.resolve(json({ output: 'late remove' })));
  expect(screen.queryByText('late remove')).toBeNull();
  expect(screen.getByRole('link', { name: 'Alpha' })).toBeTruthy();
});

it('waits for the exact path inspection, rejects stale success/failure, retains an edited name and submits a selected or new branch', async () => {
  const user = userEvent.setup(), old = deferred<Response>();
  const h = harness(async (path, init) => {
    if (path.includes('inspect?path=%2Fold')) return old.promise;
    if (init.method === 'POST') return json({ output: 'added' });
  }); await h.show(); await user.click(screen.getByRole('button', { name: '프로젝트 추가' }));
  const add = screen.getByRole('button', { name: '추가' }), path = screen.getByRole('textbox', { name: '경로' });
  expect((add as HTMLButtonElement).disabled).toBe(true);
  await user.type(path, '/old');
  await waitFor(() => expect(h.requests.some(request => request.path.includes('inspect?path=%2Fold'))).toBe(true));
  expect(value('이름')).toBe('old');
  await user.clear(screen.getByRole('textbox', { name: '이름' })); await user.type(screen.getByRole('textbox', { name: '이름' }), 'Chosen');
  await user.clear(path); await user.type(path, '/work/new');
  await waitFor(() => expect((add as HTMLButtonElement).disabled).toBe(false));
  expect(value('이름')).toBe('Chosen');
  await act(async () => old.resolve(json({ error: 'stale error' }, 500)));
  expect(screen.queryByText('stale error')).toBeNull();
  await user.click(screen.getByRole('button', { name: /통합 브랜치/ }));
  await user.click(screen.getByRole('option', { name: '새 브랜치…' }));
  expect(value('브랜치 이름')).toBe('');
  await user.click(add); expect((await screen.findByRole('alert')).textContent).toContain('브랜치 이름을 입력하세요.');
  await user.type(screen.getByRole('textbox', { name: '브랜치 이름' }), 'topic');
  await user.click(add);
  expect(posts(h).map(request => [request.path, JSON.parse(String(request.init.body))])).toEqual([
    ['/project/add', { path: '/work/new', name: 'Chosen', branch: 'topic', new_branch: true }],
  ]);
});

it('shows inspect failures, initializes a new repository and validates clone addresses without losing path or options', async () => {
  const user = userEvent.setup(); let inspect: Inspect = { ...gitInspect, state: 'invalid', failures: ['invalid path'] };
  const h = harness(async (path, init) => {
    if (path.startsWith('/api/project/inspect')) return json(inspect);
    if (init.method === 'POST') return json({});
  }); await h.show(); await user.click(screen.getByRole('button', { name: '프로젝트 추가' }));
  const path = screen.getByRole('textbox', { name: '경로' });
  await user.type(path, 'relative'); await screen.findByText('invalid path');
  inspect = { state: 'missing', branch: 'main', actions: { init: true, files: ['AGENTS.md'], guide: true } };
  await user.clear(path); await user.type(path, '/new');
  await screen.findByText('폴더 없음'); expect(value('브랜치 이름')).toBe('main');
  expect(screen.getByText(/git init/).textContent).toContain('main에 commit 1개');
  await user.click(screen.getByRole('radio', { name: '저장소 주소에서 가져오기' }));
  expect(screen.queryByRole('textbox', { name: '브랜치 이름' })).toBeNull();
  await user.click(screen.getByRole('button', { name: '추가' }));
  expect((await screen.findByRole('alert')).textContent).toContain('저장소 주소를 입력하세요.');
  await user.type(screen.getByRole('textbox', { name: '저장소 주소' }), ' https://example.org/repo.git ');
  await user.click(screen.getByRole('button', { name: '추가' }));
  expect(JSON.parse(String(posts(h)[0].init.body))).toEqual({ path: '/new', name: 'new', clone: 'https://example.org/repo.git' });
});

it('reuses the folder picker, keeps parent edits on cancel and selects a folder for one current-path inspection', async () => {
  const user = userEvent.setup();
  const h = harness(async path => {
    if (path.startsWith('/api/project/folders')) {
      const value = new URL(path, 'http://fixture.invalid').searchParams.get('path') ?? '';
      if (value === '/work/alpha') return json({ error: 'missing' }, 404);
      return json(value === '/work/chosen' ? { path: value, parent: '/work', folders: [] } : value === '/work' ? { path: '/work', parent: '/', folders: [{ path: '/work/chosen', name: 'chosen' }] } :
        value === '/' ? { path: '/', parent: '', folders: [{ path: '/work', name: 'work' }] } :
          { path: '', parent: '', folders: [{ path: '/', name: '/' }] });
    }
  }); await h.show(); const dialog = await openAction(user, '디렉터리 바꾸기');
  await user.click(within(dialog).getByRole('button', { name: '찾아보기' }));
  const picker = screen.getByRole('dialog', { name: '폴더 찾기' });
  await screen.findByText('chosen');
  await user.click(within(picker).getByText('chosen'));
  await user.click(within(picker).getByRole('button', { name: '선택' }));
  expect(value('경로')).toBe('/work/chosen');
  expect(posts(h)).toHaveLength(0);
  await user.click(within(dialog).getByRole('button', { name: '찾아보기' }));
  await user.keyboard('{Escape}');
  expect(value('경로')).toBe('/work/chosen');
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(screen.queryByRole('dialog')).toBeNull();
});

it('starts prefix edit with an empty value when project prefix is unset and shows G·T exclusion guidance', async () => {
  const user = userEvent.setup();
  const h = harness(undefined, [{ id: 'A', name: 'Alpha', path: '/work/alpha', branch: 'main' }]);
  await h.show();
  const dialog = await openAction(user, 'Goal 접두 수정');
  const input = within(dialog).getByRole('textbox', { name: 'Goal 접두' }) as HTMLInputElement;
  expect(input.value).toBe('');
  expect(dialog.textContent).toContain('G·T 제외');
});
