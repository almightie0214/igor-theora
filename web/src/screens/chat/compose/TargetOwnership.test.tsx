import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import { useAddress, useNavigate } from '../../../app/navigation';
import { createRouter } from '../../../app/route';
import type { ScreenProps } from '../../../app/route';
import { RegisteredScreens } from '../../../shell/ScreenRegion';
import { SmallLabelButton } from '../../../parts/controls';
import { HeaderServices } from '../../../header/HeaderServices';
import { ChatPane } from '../ChatPane';
import { routedTarget } from '../../workspace/navigation';
import { ComposeStorageContext, emptyDraft } from './storage';
import type { Draft } from './storage';
import { ComposeOwner } from './owner';
import { composeFixture, deferred, MemoryStorage } from './test-helpers';

const input = () => screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
const uploadInput = () => input().closest('.chat-composer')!.querySelector<HTMLInputElement>('input[type=file]')!;
function RoutedComposer({ address }: ScreenProps) {
  const target = routedTarget(address, [], 'B');
  const detail = target?.kind === 'chat' ? { phase: 'ready' as const, fresh: true,
    data: { chat: { id: target.chat, project: target.project, title: `Room ${target.chat}` }, drafts: [],
      turns: target.chat === 8 ? [{ id: 81, text: 'queued second room', delivery: 'queued', edit_version: 2 }] : [] } }
    : { phase: 'unread' as const, fresh: false };
  return <><ChatPane target={target} active attention={false} detail={detail} />
    <input aria-label="Other editor" /></>;
}
const match = createRouter([{ name: 'composer', paths: [/^\/design(?:\/|$)/], Screen: RoutedComposer }]);
function ComposerScreens() {
  const address = useAddress(), navigate = useNavigate();
  return <><SmallLabelButton onPress={() => navigate('/settings')}>Leave composer</SmallLabelButton>
    <SmallLabelButton onPress={() => navigate('/design?project=B')}>Return composer</SmallLabelButton>
    <SmallLabelButton onPress={() => navigate('/design/7?project=B')}>First chat</SmallLabelButton>
    <SmallLabelButton onPress={() => navigate('/design/8?project=B')}>Second chat</SmallLabelButton>
    <RegisteredScreens route={match(address)} address={address} fallback={<p>Other screen</p>} /></>;
}
async function roundTrip(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: 'Leave composer' }));
  expect(screen.queryByRole('textbox', { name: '메시지 (32 KiB)' })).toBeNull();
  await user.click(screen.getByRole('button', { name: 'Return composer' }));
  await waitFor(() => expect(input().disabled).toBe(false));
}
function fixture(storage = new MemoryStorage(), address = '/design?project=B') {
  history.replaceState({}, '', address);
  const reply = deferred<Response>(), arrived = deferred<void>(); let sends = 0;
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const f = composeFixture(async (path, init) => {
    if (path.startsWith('/design/send') && init.method === 'POST') {
      arrived.resolve(); return ++sends === 1 ? reply.promise : Response.json({ chat: 80, turn: 2 });
    }
    if (path === '/api/projects') return Response.json({ projects });
    if (path === '/api/design') return Response.json({ chats: [], projects });
    return Response.json({ roles: {}, models: {} });
  }, storage);
  const mounted = render(<ConsoleDataProvider store={f.store}><ComposeStorageContext value={f.storage}>
    <HeaderServices><ComposerScreens /></HeaderServices>
  </ComposeStorageContext></ConsoleDataProvider>);
  return { ...f, ...mounted, reply, arrived };
}
it.each(['edit', 'restore'] as const)('focuses the current composer on %s with an earlier chat preserved by RegisteredScreens', async mode => {
  const f = fixture(new MemoryStorage(), '/design/7?project=B'), user = userEvent.setup();
  await waitFor(() => expect(input().disabled).toBe(false));
  const first = input(); await user.type(first, 'first room draft');
  first.setSelectionRange(2, 6); fireEvent.select(first);
  await user.click(screen.getByRole('button', { name: 'Second chat' }));
  await waitFor(() => expect(input().disabled).toBe(false));
  const second = input(); expect(second).not.toBe(first); expect(first.isConnected).toBe(true);
  if (mode === 'edit') {
    await user.click(screen.getByRole('button', { name: '수정' }));
    await waitFor(() => expect(second.value).toBe('queued second room'));
    expect(f.writes()).toHaveLength(0);
  } else {
    await user.type(second, 'rejected second room');
    await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' })); await f.arrived.promise;
    await user.type(second, 'newer');
    await act(async () => f.reply.resolve(Response.json({ error: 'rejected' }, { status: 400 })));
    const restore = await screen.findByRole('button', { name: '보내지 못함 · 눌러서 입력칸으로 되돌리기' });
    await user.clear(second); await user.click(restore);
    await waitFor(() => expect(second.value).toBe('rejected second room'));
    expect(f.writes()).toHaveLength(1);
  }
  expect(document.activeElement).toBe(second);
  expect(first.value).toBe('first room draft'); expect([first.selectionStart, first.selectionEnd]).toEqual([2, 6]);
  await user.click(screen.getByRole('button', { name: 'First chat' }));
  expect(input()).toBe(first); expect(first.value).toBe('first room draft');
  expect([first.selectionStart, first.selectionEnd]).toEqual([2, 6]);
});

async function choose(project: 'Alpha' | 'Beta', user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: /프로젝트 선택 ·/ }));
  await user.click(await screen.findByRole('menuitemradio', { name: project }));
}

it.each([200, 400, 503])('keeps the new Activity visit after a late %s response without reviving the previous lease', async status => {
  const f = fixture(), user = userEvent.setup();
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'old visit');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' })); await f.arrived.promise;
  const node = input(); await roundTrip(user); expect(input()).toBe(node);
  if (status !== 400) {
    await user.type(node, 'new visit');
    await user.upload(uploadInput(), new File(['next'], 'next.txt', { type: 'text/plain' }));
    await screen.findByRole('button', { name: 'next.txt 제거' });
  }
  node.setSelectionRange(1, status === 400 ? 0 : 4); fireEvent.select(node);
  const selection = [node.selectionStart, node.selectionEnd], url = location.href;
  const outside = screen.getByRole('textbox', { name: 'Other editor' }); await user.click(outside);
  await act(async () => f.reply.resolve(Response.json(status === 200 ? { chat: 70, turn: 1 } : { error: 'old failure' }, { status })));
  expect(location.href).toBe(url); expect(input()).toBe(node); expect(node.value).toBe(status === 400 ? '' : 'new visit');
  expect([node.selectionStart, node.selectionEnd]).toEqual(selection); expect(document.activeElement).toBe(outside);
  expect(node.hasAttribute('aria-invalid')).toBe(false); expect(f.writes()).toHaveLength(1);
  if (status === 200) {
    expect(screen.getByRole('button', { name: 'next.txt 제거' })).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
    await waitFor(() => expect(location.pathname).toBe('/design/80')); expect(f.writes()).toHaveLength(2);
    expect(f.writes()[1].body).toMatchObject({ text: 'new visit' });
  } else expect(screen.getByRole('button', { name: status === 400 ? '보내지 못함 · 눌러서 입력칸으로 되돌리기' : '전송 결과 미확인 · 눌러서 다시 확인' })).toBeTruthy();
});

it('cancels an old Activity visit waiting for attachment preparation while preserving the resumed draft', async () => {
  const f = fixture(), user = userEvent.setup(), bytes = deferred<ArrayBuffer>(), reading = deferred<void>();
  class ReadingFile extends File { arrayBuffer() { reading.resolve(); return bytes.promise; } }
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'draft');
  await user.upload(uploadInput(), new ReadingFile(['x'], 'pending.txt', { type: 'text/plain' })); await reading.promise;
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  const node = input(); await roundTrip(user); expect(input()).toBe(node); await user.type(node, ' new visit');
  const url = location.href; await act(async () => bytes.resolve(new Uint8Array([120]).buffer));
  await screen.findByRole('button', { name: 'pending.txt 제거' });
  await waitFor(() => expect(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }).getAttribute('aria-disabled')).not.toBe('true'));
  expect(f.writes()).toHaveLength(0); expect(location.href).toBe(url); expect(node.value).toBe('draft new visit');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' })); await f.arrived.promise;
  expect(f.writes()[0]).toMatchObject({ path: '/design/send?project=B', body: { text: 'draft new visit' } });
  await act(async () => f.reply.resolve(Response.json({ chat: 80, turn: 1 }))); expect(location.pathname).toBe('/design/80');
});

it.each([200, 400, 503].flatMap(status => [false, true].map(roundtrip => ({ status, roundtrip }))))(
  'keeps the current new-chat address and draft after a late $status response across project navigation (roundtrip=$roundtrip)', async ({ status, roundtrip }) => {
    const f = fixture(), user = userEvent.setup();
    await waitFor(() => expect(input().disabled).toBe(false));
    await user.type(input(), 'B request'); await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' })); await f.arrived.promise;
    expect(f.writes()[0]).toMatchObject({ path: '/design/send?project=B', body: { text: 'B request' } });
    await choose('Alpha', user);
    await user.type(input(), 'new flow');
    await user.upload(uploadInput(), new File(['next'], 'next.txt', { type: 'text/plain' }));
    await screen.findByRole('button', { name: 'next.txt 제거' });
    if (roundtrip) await choose('Beta', user);
    input().setSelectionRange(1, 4); fireEvent.select(input()); const node = input(), url = location.href;
    const outside = screen.getByRole('textbox', { name: 'Other editor' }); await user.click(outside);
    await act(async () => f.reply.resolve(Response.json(status === 200 ? { chat: 70, turn: 1 } : { error: 'B failed' }, { status })));
    expect(location.href).toBe(url); expect(input()).toBe(node); expect(input().value).toBe('new flow');
    expect([node.selectionStart, node.selectionEnd]).toEqual([1, 4]); expect(document.activeElement).toBe(outside);
    expect(screen.getByRole('button', { name: 'next.txt 제거' })).toBeTruthy();
    expect(f.writes()).toHaveLength(1);
    await waitFor(() => expect(f.storage.values.get('new')?.text).toBe('new flow'));
    const reopened = new ComposeOwner(f.storage); await reopened.load('new');
    expect(reopened.get('new').draft.files.map(file => file.name)).toEqual(['next.txt']);
    expect([reopened.get('new').draft.start, reopened.get('new').draft.end]).toEqual([1, 4]);
    if (status === 503 && !roundtrip) {
      await user.click(screen.getByRole('button', { name: '전송 결과 미확인 · 눌러서 다시 확인' }));
      await waitFor(() => expect(f.writes()).toHaveLength(2)); expect(f.writes()[1]).toEqual(f.writes()[0]);
      expect(location.href).toBe(url); expect(input().value).toBe('new flow'); expect(document.activeElement).not.toBe(input());
    }
    if (status === 200) {
      await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
      await waitFor(() => expect(f.writes()).toHaveLength(2));
      expect(f.writes()[1]).toMatchObject({ path: `/design/send?project=${roundtrip ? 'B' : 'A'}`, body: { text: 'new flow' } });
    }
  },
);

it.each([false, true])('cancels preparation rather than sending a changed project after attachment reading (roundtrip=%s)', async roundtrip => {
  const f = fixture(), user = userEvent.setup(), bytes = deferred<ArrayBuffer>(), reading = deferred<void>();
  class ReadingFile extends File { arrayBuffer() { reading.resolve(); return bytes.promise; } }
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'shared draft');
  await user.upload(uploadInput(), new ReadingFile(['x'], 'pending.txt', { type: 'text/plain' }));
  await reading.promise; await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await choose('Alpha', user); if (roundtrip) await choose('Beta', user);
  const url = location.href; await user.type(input(), ' new visit');
  await act(async () => bytes.resolve(new Uint8Array([120]).buffer));
  await screen.findByRole('button', { name: 'pending.txt 제거' });
  await waitFor(() => expect(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }).getAttribute('aria-disabled')).not.toBe('true'));
  expect(f.writes()).toHaveLength(0); expect(location.href).toBe(url); expect(input().value).toBe('shared draft new visit');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' })); await f.arrived.promise;
  expect(f.writes()[0]).toMatchObject({ path: `/design/send?project=${roundtrip ? 'B' : 'A'}`, body: { text: 'shared draft new visit' } });
  await act(async () => f.reply.resolve(Response.json({ chat: 80, turn: 1 })));
  expect(location.pathname).toBe('/design/80');
});

it.each(['reply', 'load', 'save', 'occupied'] as const)('preserves the new visit and its pending attachment through accepted-room %s completion', async boundary => {
  const destination = '["B","chat",70]', entered = deferred<void>(), release = deferred<void>();
  class Storage extends MemoryStorage {
    async load(key: string): Promise<Draft | undefined> {
      if (boundary === 'load' && key === destination) { entered.resolve(); await release.promise; }
      return super.load(key);
    }
    async save(key: string, draft: Draft) {
      if (boundary === 'save' && key === destination) { entered.resolve(); await release.promise; }
      return super.save(key, draft);
    }
  }
  const storage = new Storage();
  if (boundary === 'occupied') storage.values.set(destination, { ...emptyDraft(), text: 'independent B draft' });
  const f = fixture(storage), user = userEvent.setup(), bytes = deferred<ArrayBuffer>(), reading = deferred<void>();
  class ReadingFile extends File { arrayBuffer() { reading.resolve(); return bytes.promise; } }
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'B request');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' })); await f.arrived.promise;
  if (boundary === 'save') await user.type(input(), 'carried in B');
  if (boundary === 'load' || boundary === 'save') { await act(async () => f.reply.resolve(Response.json({ chat: 70, turn: 1 }))); await entered.promise; }
  await choose('Alpha', user); await user.type(input(), 'A draft');
  await user.upload(uploadInput(), new ReadingFile(['late'], 'late.txt', { type: 'text/plain' }));
  await reading.promise; const url = location.href;
  const outside = screen.getByRole('textbox', { name: 'Other editor' }); await user.click(outside);
  await act(async () => { if (boundary === 'reply' || boundary === 'occupied') f.reply.resolve(Response.json({ chat: 70, turn: 1 })); else release.resolve(); });
  await act(async () => bytes.resolve(new TextEncoder().encode('late').buffer));
  await screen.findByRole('button', { name: 'late.txt 제거' });
  expect(location.href).toBe(url); expect(input().value).toBe('A draft'); expect(document.activeElement).toBe(outside);
  await waitFor(() => expect(storage.values.get('new')?.files[0]?.name).toBe('late.txt'));
  const reopened = new ComposeOwner(storage); await reopened.load('new'); await reopened.load(destination);
  expect(reopened.get('new').draft.text).toBe('A draft'); expect(reopened.get('new').draft.requests).toHaveLength(0);
  expect(reopened.get(destination).draft.text).toBe(boundary === 'save' ? 'carried in B' : boundary === 'occupied' ? 'independent B draft' : '');
  expect(reopened.get(destination).draft.files).toHaveLength(0); expect(f.writes()).toHaveLength(1);
});

it.each(['automatic', 'explicit'].flatMap(mode => ['project', 'activity'].map(via => ({ mode, via }))))(
  'does not restore into a different visit after waiting for file reading ($mode/$via)', async ({ mode, via }) => {
  const f = fixture(), user = userEvent.setup(), bytes = deferred<ArrayBuffer>(), reading = deferred<void>();
  class BrokenFile extends File { arrayBuffer() { reading.resolve(); return bytes.promise.then(() => { throw new Error('read failed'); }); } }
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'B request');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' })); await f.arrived.promise;
  if (mode === 'explicit') {
    await user.type(input(), 'keep rejection');
    await act(async () => f.reply.resolve(Response.json({ error: 'B failed' }, { status: 400 })));
    await screen.findByRole('button', { name: '보내지 못함 · 눌러서 입력칸으로 되돌리기' }); await user.clear(input());
  } else if (via === 'project') await choose('Alpha', user);
  await user.upload(uploadInput(), new BrokenFile(['x'], 'broken.txt', { type: 'text/plain' })); await reading.promise;
  if (mode === 'explicit') {
    await user.click(screen.getByRole('button', { name: '보내지 못함 · 눌러서 입력칸으로 되돌리기' }));
    if (via === 'project') await choose('Alpha', user); else await roundTrip(user);
  } else {
    await act(async () => f.reply.resolve(Response.json({ error: 'B failed' }, { status: 400 })));
    if (via === 'activity') await roundTrip(user);
  }
  const url = location.href, outside = screen.getByRole('textbox', { name: 'Other editor' }); await user.click(outside);
  await act(async () => bytes.resolve(new Uint8Array([120]).buffer));
  expect(location.href).toBe(url); expect(input().value).toBe(''); expect(document.activeElement).toBe(outside);
  expect(screen.getByRole('button', { name: '보내지 못함 · 눌러서 입력칸으로 되돌리기' })).toBeTruthy(); expect(f.writes()).toHaveLength(1);
});

it('closes and hides the new-chat project picker and returns focus to composer when the project list becomes empty', async () => {
  history.replaceState({}, '', '/design?project=B');
  let registered = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const storage = new MemoryStorage();
  const store = new ConsoleStore(new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: registered });
    if (path === '/api/design') return Response.json({ chats: [], projects: registered });
    return Response.json({ roles: {}, models: {} });
  }));
  store.setVisible(true);
  const user = userEvent.setup();
  render(<ConsoleDataProvider store={store}><ComposeStorageContext value={storage}>
    <HeaderServices><ComposerScreens /></HeaderServices>
  </ComposeStorageContext></ConsoleDataProvider>);

  await waitFor(() => expect(input().disabled).toBe(false));
  const trigger = await screen.findByRole('button', { name: /프로젝트 선택 · Beta/ });
  await user.click(trigger);
  expect(await screen.findByRole('menu', { name: '프로젝트 선택' })).toBeTruthy();

  // Emptying the project list closes the open menu, hides the picker, and focuses the composer.
  registered = [];
  act(() => { store.tables({ project: 'B', tables: ['projects'] }); });
  await waitFor(() => expect(screen.queryByRole('button', { name: /프로젝트 선택/ })).toBeNull());
  expect(screen.queryByRole('menu', { name: '프로젝트 선택' })).toBeNull();
  expect(document.activeElement).toBe(input());
});
