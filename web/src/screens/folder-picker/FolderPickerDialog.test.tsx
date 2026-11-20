import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { Button, TextInput } from '../../parts/controls';
import { Dialog } from '../../parts/surfaces';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import type { Fetch } from '../../data';
import { base, deferred } from '../../data/test-helpers';
import { FolderPickerDialog } from './FolderPickerDialog';
import type { FolderItem, FolderListing } from './tree';

type Reply = { ok: true; body: unknown } | { ok: false; status: number; message: string };

function ok(body: unknown): Reply { return { ok: true, body }; }
function fail(message: string, status = 400): Reply { return { ok: false, status, message }; }

function list(path: string, parent: string, names: string[] = []): FolderListing {
  return { path, parent, folders: names.map(name => ({ name, path: `${path === '/' ? '' : path}/${name}` })) };
}

function wire(map: Map<string, Reply | Promise<Reply>>, path: string, parent: string, folders: FolderItem[]) {
  map.set(path, ok({ path, parent, folders }));
}

function show(map: Map<string, Reply | Promise<Reply>>, path: string, parent: string, names: string[] = []) {
  map.set(path, ok(list(path, parent, names)));
}

function createHarness(currentProjectPath = '/isolated/A') {
  const answers = new Map<string, Reply | Promise<Reply>>();
  const folderReads: string[] = [];
  const creates: { path: string; name: string }[] = [];
  let createReply: () => Reply | Promise<Reply> = () => ok({ path: '/isolated/new' });

  const seedRoots = () => {
    show(answers, '/isolated', '/', ['A', 'B']);
    show(answers, '/', '', ['isolated']);
    wire(answers, '', '', [{ name: '/', path: '/' }]);
  };
  seedRoots();

  const fetcher: Fetch = async (path, init) => {
    const url = new URL(path, 'http://fixture.invalid');
    if (url.pathname === '/api/project/folders') {
      const value = url.searchParams.get('path') ?? '';
      folderReads.push(value);
      const entry = answers.get(value);
      if (!entry) throw new Error(`unexpected folder read: ${value}`);
      const reply = await entry;
      return reply.ok
        ? new Response(JSON.stringify(reply.body), { status: 200 })
        : new Response(JSON.stringify({ error: reply.message }), { status: reply.status });
    }
    if (url.pathname === '/project/folder') {
      creates.push(JSON.parse(String(init.body)) as { path: string; name: string });
      const reply = await createReply();
      return reply.ok
        ? new Response(JSON.stringify(reply.body), { status: 200 })
        : new Response(JSON.stringify({ error: reply.message }), { status: reply.status });
    }
    throw new Error(`unexpected request: ${path}`);
  };

  const store = new ConsoleStore(new ApiClient(fetcher));
  const msg = base('A');
  store.base({
    sources: [{
      ...msg.sources[0],
      snapshot: { ...msg.sources[0].snapshot, project: { id: 'A', name: 'A', path: currentProjectPath } },
    }],
  });

  function Host({ initialInput = '' }: { initialInput?: string }) {
    const [parentOpen, setParentOpen] = useState(false);
    const [pickerOpen, setPickerOpen] = useState(false);
    const [pathValue, setPathValue] = useState(initialInput);
    const [picked, setPicked] = useState('');
    return <ConsoleDataProvider store={store}>
      <Dialog isOpen={parentOpen} onOpenChange={setParentOpen} title="프로젝트 추가" trigger={<Button>프로젝트 추가</Button>}>
        <TextInput label="경로" value={pathValue} onChange={setPathValue} />
        <Button onPress={() => setPickerOpen(true)}>찾아보기</Button>
        <p data-testid="picked-result">{picked}</p>
        <FolderPickerDialog isOpen={pickerOpen} onOpenChange={setPickerOpen} initialPath={pathValue}
          onPick={value => { setPathValue(value); setPicked(value); }} />
      </Dialog>
    </ConsoleDataProvider>;
  }

  return {
    answers, folderReads, creates, seedRoots, Host,
    setCreateReply(next: () => Reply | Promise<Reply>) { createReply = next; },
  };
}

function visibleRows(dialog: HTMLElement) {
  return [...dialog.querySelectorAll<HTMLElement>('[role="row"]')];
}

function rowByPath(dialog: HTMLElement, path: string) {
  const row = visibleRows(dialog).find(el => el.dataset.path === path);
  expect(row, `visible row ${path}`).toBeTruthy();
  return row!;
}

function rowNames(dialog: HTMLElement) {
  return visibleRows(dialog).map(row => row.querySelector('.folder-picker-name')?.textContent ?? '');
}

function rowLevels(dialog: HTMLElement) {
  return visibleRows(dialog).map(row => Number(row.getAttribute('aria-level')));
}

function expectSelected(dialog: HTMLElement, path: string) {
  expect(within(dialog).getByRole('status').textContent).toBe(path);
  expect(visibleRows(dialog).filter(r => r.getAttribute('aria-selected') === 'true').map(r => r.dataset.path)).toEqual([path]);
}

async function openPicker(user: ReturnType<typeof userEvent.setup>, h: ReturnType<typeof createHarness>, initialInput = '') {
  render(<h.Host initialInput={initialInput} />);
  await user.click(screen.getByRole('button', { name: '프로젝트 추가' }));
  await user.click(screen.getByRole('button', { name: '찾아보기' }));
  return screen.getByRole('dialog', { name: '폴더 찾기' });
}

it('opens over a parent dialog, shows initial loading state, resolves ancestor chain, and restores focus on cancel and Escape', async () => {
    const user = userEvent.setup();
    const h = createHarness('/isolated/A');
    const pendingInitial = deferred<Reply>();
    h.answers.set('/isolated', pendingInitial.promise);
    const dialog = await openPicker(user, h);

    expect(within(dialog).getAllByRole('status').map(node => node.textContent)).toEqual(['폴더를 고르세요', '불러오는 중']);
    expect(dialog.querySelector('[aria-busy="true"]')).toBeTruthy();

    await act(async () => { pendingInitial.resolve(ok(list('/isolated', '/', ['A', 'B']))); });
    await waitFor(() => expect(rowNames(dialog)).toEqual(['/', 'isolated', 'A', 'B']));
    expect(within(dialog).queryByText('불러오는 중')).toBeNull();
    expect(dialog.querySelector('[aria-busy="true"]')).toBeNull();
    expect(h.folderReads).toEqual(['/isolated', '/', '']);
    expect(rowLevels(dialog)).toEqual([1, 2, 3, 3]);
    expectSelected(dialog, '/isolated');
    expect(document.activeElement).toBe(within(dialog).getByRole('button', { name: '취소' }));

    await user.click(within(dialog).getByRole('button', { name: '취소' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '폴더 찾기' })).toBeNull());
    expect(screen.getByRole('dialog', { name: '프로젝트 추가' })).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '찾아보기' })));

    h.answers.set('/isolated/missing', fail('폴더가 없습니다', 404));
    const pathInput = screen.getByRole('textbox', { name: '경로' });
    await user.type(pathInput, '/isolated/missing');
    const readStart = h.folderReads.length;
    await user.click(screen.getByRole('button', { name: '찾아보기' }));
    const reopened = screen.getByRole('dialog', { name: '폴더 찾기' });
    await waitFor(() => expectSelected(reopened, '/isolated'));
    expect(h.folderReads.slice(readStart)).toEqual(['/isolated/missing', '/isolated', '/', '']);

    await waitFor(() => expect(document.activeElement).toBe(within(reopened).getByRole('button', { name: '취소' })));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '폴더 찾기' })).toBeNull());
    expect(screen.getByRole('dialog', { name: '프로젝트 추가' })).toBeTruthy();
    expect((pathInput as HTMLInputElement).value).toBe('/isolated/missing');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '찾아보기' })));
  });

  it('supports keyboard tree navigation, async expansion, IME guard, and leaf handling', async () => {
    const user = userEvent.setup();
    const h = createHarness();
    show(h.answers, '/isolated/B', '/isolated', []);
    const dialog = await openPicker(user, h, '/isolated');
    await waitFor(() => expectSelected(dialog, '/isolated'));

    act(() => { rowByPath(dialog, '/isolated').focus(); });
    await user.keyboard('{ArrowDown}');
    expectSelected(dialog, '/isolated/A');
    expect(document.activeElement).toBe(rowByPath(dialog, '/isolated/A'));

    await user.keyboard('{ArrowUp}');
    expectSelected(dialog, '/isolated');

    await user.keyboard('{ArrowDown}');
    const pendingA = deferred<Reply>();
    h.answers.set('/isolated/A', pendingA.promise);
    const readStart = h.folderReads.length;
    await user.keyboard('{ArrowRight}');
    expect(rowByPath(dialog, '/isolated/A').getAttribute('data-busy')).toBe('true');
    await user.keyboard('{ArrowRight}');
    expect(h.folderReads.slice(readStart)).toEqual(['/isolated/A']);

    await act(async () => { pendingA.resolve(ok(list('/isolated/A', '/isolated', ['child']))); });
    await waitFor(() => expect(rowByPath(dialog, '/isolated/A').getAttribute('aria-expanded')).toBe('true'));
    expectSelected(dialog, '/isolated/A');

    await user.keyboard('{ArrowRight}');
    expectSelected(dialog, '/isolated/A/child');
    await user.keyboard('{ArrowUp}');
    expectSelected(dialog, '/isolated/A');
    await user.keyboard('{ArrowLeft}');
    expect(rowByPath(dialog, '/isolated/A').getAttribute('aria-expanded')).toBe('false');
    await user.keyboard('{ArrowLeft}');
    expectSelected(dialog, '/isolated');

    await user.keyboard('{End}');
    expectSelected(dialog, '/isolated/B');
    await user.keyboard('{Home}');
    expectSelected(dialog, '/');
    await user.keyboard('{Enter}');
    await waitFor(() => expect(rowNames(dialog)).toEqual(['/']));
    await user.keyboard('{Enter}');
    await waitFor(() => expect(rowNames(dialog)).toEqual(['/', 'isolated', 'A', 'B']));

    await user.keyboard('{End}{ArrowUp}');
    expectSelected(dialog, '/isolated/A');
    await user.keyboard('{Enter}');
    await waitFor(() => expect(rowNames(dialog)).toEqual(['/', 'isolated', 'A', 'child', 'B']));

    // IME composing keys must be ignored without navigating or reading.
    await user.keyboard('{ArrowDown}{ArrowDown}');
    expectSelected(dialog, '/isolated/B');
    const beforeCompose = rowNames(dialog);
    const readsBeforeCompose = h.folderReads.length;
    for (const key of ['ArrowDown', 'ArrowUp', 'ArrowRight', 'ArrowLeft', 'Home', 'End', 'Enter']) {
      fireEvent.keyDown(rowByPath(dialog, '/isolated/B'), { key, isComposing: true });
      expectSelected(dialog, '/isolated/B');
      expect(rowNames(dialog)).toEqual(beforeCompose);
      expect(h.folderReads.length).toBe(readsBeforeCompose);
    }

    // Expanding an empty folder drops aria-expanded and never re-reads.
    await user.keyboard('{ArrowRight}');
    await waitFor(() => expect(rowByPath(dialog, '/isolated/B').hasAttribute('aria-expanded')).toBe(false));
    const readsAfterLeaf = h.folderReads.length;
    await user.keyboard('{ArrowRight}{Enter}');
    expect(h.folderReads.length).toBe(readsAfterLeaf);
  });

  it('handles pointer toggle, double-click, loading toggle race, and read failures', async () => {
    const user = userEvent.setup();
    const h = createHarness();
    show(h.answers, '/isolated/A', '/isolated', ['child']);
    show(h.answers, '/isolated/B', '/isolated', ['other']);
    const dialog = await openPicker(user, h);
    await waitFor(() => expectSelected(dialog, '/isolated'));

    const beforeClick = h.folderReads.length;
    await user.click(rowByPath(dialog, '/isolated/A'));
    expectSelected(dialog, '/isolated/A');
    expect(h.folderReads.length).toBe(beforeClick);

    const chevronA = rowByPath(dialog, '/isolated/A').querySelector<HTMLElement>('.folder-picker-chevron')!;
    await user.click(chevronA);
    await waitFor(() => expect(rowNames(dialog)).toEqual(['/', 'isolated', 'A', 'child', 'B']));
    expect(rowByPath(dialog, '/isolated/A/child').getAttribute('aria-level')).toBe('4');

    const cachedStart = h.folderReads.length;
    await user.click(chevronA);
    expect(rowByPath(dialog, '/isolated/A').getAttribute('aria-expanded')).toBe('false');
    await user.dblClick(rowByPath(dialog, '/isolated/A'));
    expect(rowByPath(dialog, '/isolated/A').getAttribute('aria-expanded')).toBe('true');
    expect(h.folderReads.length).toBe(cachedStart);

    // Loading node keeps one request and honors the latest collapse toggle.
    const pendingB = deferred<Reply>();
    h.answers.set('/isolated/B', pendingB.promise);
    const startB = h.folderReads.length;
    await user.dblClick(rowByPath(dialog, '/isolated/B'));
    expect(rowByPath(dialog, '/isolated/B').getAttribute('data-busy')).toBe('true');
    const chevronB = rowByPath(dialog, '/isolated/B').querySelector<HTMLElement>('.folder-picker-chevron')!;
    await user.click(chevronB);
    expect(h.folderReads.slice(startB)).toEqual(['/isolated/B']);
    await act(async () => { pendingB.resolve(ok(list('/isolated/B', '/isolated', ['other']))); });
    await waitFor(() => expect(rowByPath(dialog, '/isolated/B').getAttribute('data-busy')).toBeNull());
    expect(rowByPath(dialog, '/isolated/B').getAttribute('aria-expanded')).toBe('false');
    await user.click(chevronB);
    expect(rowByPath(dialog, '/isolated/B/other')).toBeTruthy();
    expect(h.folderReads.length).toBe(startB + 1);

    // Read error on unloaded folder appears in alert and clears when another folder is selected.
    await user.click(within(dialog).getByRole('button', { name: '취소' }));
    h.answers.set('/isolated/A', fail('읽기 거부'));
    await user.click(screen.getByRole('button', { name: '찾아보기' }));
    const fresh = screen.getByRole('dialog', { name: '폴더 찾기' });
    await waitFor(() => expectSelected(fresh, '/isolated'));
    await user.click(rowByPath(fresh, '/isolated/A').querySelector<HTMLElement>('.folder-picker-chevron')!);
    await waitFor(() => expect(within(fresh).getByRole('alert').textContent).toContain('읽기 거부'));
    expect(rowByPath(fresh, '/isolated/A').getAttribute('aria-expanded')).toBe('false');
    await user.click(rowByPath(fresh, '/isolated/B'));
    expect(within(fresh).queryByRole('alert')).toBeNull();
});

  it('creates folders, locks controls while busy, preserves failed input, and picks selected folder', async () => {
    const user = userEvent.setup();
    const h = createHarness();
    const dialog = await openPicker(user, h);
    await waitFor(() => expectSelected(dialog, '/isolated'));

    await user.click(within(dialog).getByRole('button', { name: '새 폴더' }));
    const nameInput = within(dialog).getByRole('textbox', { name: '새 폴더 이름' }) as HTMLInputElement;
    expect(document.activeElement).toBe(nameInput);
    await user.click(within(dialog).getAllByRole('button', { name: '취소' })[0]);
    expect(within(dialog).queryByRole('textbox', { name: '새 폴더 이름' })).toBeNull();
    await waitFor(() => expect(document.activeElement).toBe(within(dialog).getByRole('button', { name: '새 폴더' })));

    await user.click(within(dialog).getByRole('button', { name: '새 폴더' }));
    const input = within(dialog).getByRole('textbox', { name: '새 폴더 이름' });
    await user.type(input, 'new');
    const pendingCreate = deferred<Reply>();
    h.setCreateReply(() => pendingCreate.promise);
    const createBtn = within(dialog).getByRole('button', { name: '만들기' }) as HTMLButtonElement;
    await user.click(createBtn);
    expect(createBtn.disabled).toBe(true);
    expect(createBtn.getAttribute('aria-busy')).toBe('true');
    expect(h.creates).toEqual([{ path: '/isolated', name: 'new' }]);

    const busyReads = h.folderReads.length;
    fireEvent.keyDown(rowByPath(dialog, '/isolated'), { key: 'ArrowDown' });
    expectSelected(dialog, '/isolated');
    expect(h.folderReads.length).toBe(busyReads);

    show(h.answers, '/isolated', '/', ['A', 'B', 'new']);
    await act(async () => { pendingCreate.resolve(ok({ path: '/isolated/new' })); });
    await waitFor(() => expectSelected(dialog, '/isolated/new'));
    expect(within(dialog).queryByRole('textbox', { name: '새 폴더 이름' })).toBeNull();

    // Creation failure keeps input intact and shows error alert.
    await user.click(within(dialog).getByRole('button', { name: '새 폴더' }));
    const dupInput = within(dialog).getByRole('textbox', { name: '새 폴더 이름' }) as HTMLInputElement;
    await user.type(dupInput, 'duplicate');
    h.setCreateReply(() => fail('이미 있는 이름입니다'));
    await user.keyboard('{Enter}');
    await waitFor(() => expect(within(dialog).getByRole('alert').textContent).toContain('이미 있는 이름입니다'));
    expect(within(dialog).getByRole('button', { name: '만들기' }).getAttribute('aria-busy')).toBeNull();
    expect(dupInput.value).toBe('duplicate');
    expectSelected(dialog, '/isolated/new');

    await user.click(within(dialog).getByRole('button', { name: '선택' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '폴더 찾기' })).toBeNull());
    expect(screen.getByTestId('picked-result').textContent).toBe('/isolated/new');
  });

  it('recovers selection when stale reload fails and discards superseded or closed responses', async () => {
    const user = userEvent.setup();
    const h = createHarness();
    const dialog = await openPicker(user, h);
    await waitFor(() => expectSelected(dialog, '/isolated'));

    // Create succeeds, immediate parent refresh fails -> stale remains true.
    await user.click(within(dialog).getByRole('button', { name: '새 폴더' }));
    await user.type(within(dialog).getByRole('textbox', { name: '새 폴더 이름' }), 'created');
    h.setCreateReply(() => ok({ path: '/isolated/created' }));
    h.answers.set('/isolated', fail('다시 읽기 거부'));
    await user.click(within(dialog).getByRole('button', { name: '만들기' }));
    await waitFor(() => expect(within(dialog).getByRole('alert').textContent).toContain('다시 읽기 거부'));
    expectSelected(dialog, '/isolated');

    // Collapse then reopen triggers stale read; moving to child and failing moves selection back to parent.
    const chevronIso = rowByPath(dialog, '/isolated').querySelector<HTMLElement>('.folder-picker-chevron')!;
    await user.click(chevronIso);
    const pendingStale = deferred<Reply>();
    h.answers.set('/isolated', pendingStale.promise);
    await user.click(chevronIso);
    act(() => { rowByPath(dialog, '/isolated').focus(); });
    await user.keyboard('{ArrowRight}');
    expectSelected(dialog, '/isolated/A');
    await act(async () => { pendingStale.resolve(fail('재조회 거부')); });
    await waitFor(() => expect(within(dialog).getByRole('alert').textContent).toContain('재조회 거부'));
    expectSelected(dialog, '/isolated');
    expect(rowByPath(dialog, '/isolated').getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(rowByPath(dialog, '/isolated'));

    // Re-expand /isolated once fixed, then supersede an older read on /isolated/B.
    show(h.answers, '/isolated', '/', ['A', 'B', 'created']);
    await user.click(chevronIso);
    await waitFor(() => expect(rowByPath(dialog, '/isolated/created')).toBeTruthy());

    await user.click(rowByPath(dialog, '/isolated/B'));
    const pendingOldB = deferred<Reply>();
    h.answers.set('/isolated/B', pendingOldB.promise);
    await user.click(rowByPath(dialog, '/isolated/B').querySelector<HTMLElement>('.folder-picker-chevron')!);
    await user.click(within(dialog).getByRole('button', { name: '새 폴더' }));
    await user.type(within(dialog).getByRole('textbox', { name: '새 폴더 이름' }), 'fresh');
    h.setCreateReply(() => ok({ path: '/isolated/B/fresh' }));
    show(h.answers, '/isolated/B', '/isolated', ['fresh']);
    await user.click(within(dialog).getByRole('button', { name: '만들기' }));
    await waitFor(() => expectSelected(dialog, '/isolated/B/fresh'));
    const acceptedNames = rowNames(dialog);
    await act(async () => { pendingOldB.resolve(fail('늦은 오류')); });
    expect(rowNames(dialog)).toEqual(acceptedNames);
    expect(within(dialog).queryByRole('alert')).toBeNull();
});

it('discards stale open responses after close/reopen and canonicalizes Windows paths', async () => {
  const user = userEvent.setup();
  const h = createHarness();
  const pendingClosed = deferred<Reply>();
  h.answers.set('/isolated', pendingClosed.promise);
  const dialog = await openPicker(user, h, '/isolated');
  await user.click(within(dialog).getByRole('button', { name: '취소' }));

  show(h.answers, '/isolated', '/', ['B']);
  await user.click(screen.getByRole('button', { name: '찾아보기' }));
  const reopened = screen.getByRole('dialog', { name: '폴더 찾기' });
  await waitFor(() => expect(rowNames(reopened)).toEqual(['/', 'isolated', 'B']));
  await act(async () => { pendingClosed.resolve(ok(list('/isolated', '/', ['old visit']))); });
  expect(rowNames(reopened)).toEqual(['/', 'isolated', 'B']);
  await user.click(within(reopened).getByRole('button', { name: '취소' }));

  wire(h.answers, 'i:\\work\\sub', 'i:\\work', [{ name: 'x', path: 'i:\\work\\sub\\x' }]);
  wire(h.answers, 'i:\\work', 'i:\\', [{ name: 'Sub', path: 'i:\\work\\Sub' }]);
  wire(h.answers, 'i:\\', '', [{ name: 'Work', path: 'i:\\Work' }]);
  wire(h.answers, '', '', [{ name: 'I:\\', path: 'I:\\' }]);
  const pathInput = screen.getByRole('textbox', { name: '경로' });
  await user.clear(pathInput);
  await user.type(pathInput, 'i:\\work\\sub');
  await user.click(screen.getByRole('button', { name: '찾아보기' }));
  const winDialog = screen.getByRole('dialog', { name: '폴더 찾기' });
  await waitFor(() => expectSelected(winDialog, 'I:\\Work\\Sub'));
  expect(rowNames(winDialog)).toEqual(['I:\\', 'Work', 'Sub', 'x']);
  expect(rowLevels(winDialog)).toEqual([1, 2, 3, 4]);
  await user.click(within(winDialog).getByRole('button', { name: '선택' }));
  expect(screen.getByTestId('picked-result').textContent).toBe('I:\\Work\\Sub');
});

  it('starts unselected with disabled actions when current project is root', async () => {
    const user = userEvent.setup();
    const h = createHarness('/');
    h.answers.clear();
    wire(h.answers, '', '', [{ name: '/', path: '/' }]);
    const dialog = await openPicker(user, h);

    await waitFor(() => expect(rowNames(dialog)).toEqual(['/']));
    expect(h.folderReads).toEqual(['']);
    expect(within(dialog).getByRole('status').textContent).toBe('폴더를 고르세요');
    expect((within(dialog).getByRole('button', { name: '새 폴더' }) as HTMLButtonElement).disabled).toBe(true);
    expect((within(dialog).getByRole('button', { name: '선택' }) as HTMLButtonElement).disabled).toBe(true);

    const beforeDown = h.folderReads.length;
    act(() => { rowByPath(dialog, '/').focus(); });
    await user.keyboard('{ArrowDown}');
    expectSelected(dialog, '/');
    expect(h.folderReads.length).toBe(beforeDown);
    expect((within(dialog).getByRole('button', { name: '새 폴더' }) as HTMLButtonElement).disabled).toBe(false);
    expect((within(dialog).getByRole('button', { name: '선택' }) as HTMLButtonElement).disabled).toBe(false);
});
