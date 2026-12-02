import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { readAddress } from '../app/address';
import type { Route } from '../app/route';
import { Activity, useContext, useLayoutEffect, useRef, useState } from 'react';
import { ReloadActivity, useReloadDraft } from '../header/ReloadBoundary';
import { TablePublicationContext } from '../parts/table/types';
import { MAX_RETAINED_SCREENS, RegisteredScreens, ScreenRegion } from './ScreenRegion';

// Unit boundary: hold publication explicitly. Actual Aria publication is covered
// by ScreenReturnIntegration, rather than pretending this region is a grid.
async function deferredRegion() {
  let release = () => {};
  function Content() {
    const publish = useContext(TablePublicationContext), ref = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
      const node = ref.current!;
      publish?.(node, false); release = () => publish?.(node, true);
      return () => publish?.(node, null);
    }, [publish]);
    return <><button>Local control</button><div ref={ref} className="table-scroll" role="region" aria-label="Tasks" tabIndex={0}>
      <a href="/goal/g?project=A">Goal</a>
    </div></>;
  }
  const element = (visible: boolean, scope: string) => <><button>Header control</button>
    <Activity mode={visible ? 'visible' : 'hidden'}><ScreenRegion returnScope={scope}><Content /></ScreenRegion></Activity></>;
  let view!: ReturnType<typeof render>;
  await act(async () => { view = render(element(true, 'A')); });
  const go = async (visible: boolean, scope = 'A') => {
    await act(async () => view.rerender(element(visible, scope)));
    // happy-dom does not blur a node when Activity sets display:none.
    if (!visible && document.activeElement instanceof HTMLElement) document.activeElement.blur();
  };
  const target = screen.getByRole('link'); target.focus();
  return { ...view, target, go, release: async () => { await act(async () => release()); } };
}

it.each(['header', 'local', 'pointer', 'keyboard'] as const)('cancels the pending return on %s movement, even before publication', async kind => {
  const f = await deferredRegion(), scroll = screen.getByRole('region'); scroll.scrollTop = 81;
  await f.go(false); scroll.scrollTop = 0; await f.go(true);
  expect(scroll.scrollTop).toBe(0);
  const next = screen.getByRole('button', { name: kind === 'header' ? 'Header control' : 'Local control' });
  if (kind === 'pointer') fireEvent.pointerDown(next);
  else if (kind === 'keyboard') fireEvent.keyDown(next, { key: 'Tab' });
  else next.focus();
  const active = document.activeElement; await f.release();
  expect(document.activeElement).toBe(active); expect(document.activeElement).not.toBe(f.target);
  expect(scroll.scrollTop).toBe(0);
  await act(async () => f.unmount());
});
it.each(['row', 'control'])('ends %s success, rehidden and unmounted attempts without a later focus or scroll reclaim', async target => {
  const f = await deferredRegion(), scroll = screen.getByRole('region'); scroll.scrollTop = 81;
  const destination = target === 'row' ? f.target : screen.getByRole('button', { name: 'Local control' }); destination.focus();
  await f.go(false); scroll.scrollTop = 0; await f.go(true);
  expect(scroll.scrollTop).toBe(0); expect(document.activeElement).not.toBe(destination);
  await f.release();
  expect(scroll.scrollTop).toBe(81); expect(document.activeElement).toBe(destination);
  const header = screen.getByRole('button', { name: 'Header control' }); header.focus(); scroll.scrollTop = 19;
  await f.release(); await act(async () => { f.target.textContent = 'Updated Goal'; });
  expect(document.activeElement).toBe(header); expect(scroll.scrollTop).toBe(19);
  f.target.focus(); await f.go(false); await f.go(true); await f.go(false); header.focus(); await f.release();
  expect(document.activeElement).toBe(header);
  await f.go(true); await act(async () => f.unmount()); await f.release(); expect(document.activeElement).toBe(document.body);
});
it('permanently cancels a pending attempt when its screen is hidden and shown again', async () => {
  const f = await deferredRegion(); await f.go(false); await f.go(true);
  const root = f.target.closest<HTMLElement>('.shell-screen')!;
  await act(async () => { root.hidden = true; });
  await act(async () => { root.hidden = false; });
  await f.release(); expect(document.activeElement).not.toBe(f.target);
  await act(async () => f.unmount());
});
it('does not apply the old list identity or scroll to a different list', async () => {
  const f = await deferredRegion(), scroll = screen.getByRole('region'); scroll.scrollTop = 81;
  await f.go(false); scroll.scrollTop = 0; await f.go(true, 'B'); await f.release();
  expect(document.activeElement).not.toBe(f.target); expect(scroll.scrollTop).toBe(0);
  await act(async () => f.unmount());
});

function Draft() { return <textarea aria-label="draft" />; }
function address(path: string) { return readAddress(new URL(path, 'http://localhost')); }
async function mount(name: string, path: string) {
  const route: Route = { name, paths: [/.*/], Screen: Draft };
  let view!: ReturnType<typeof render>;
  await act(async () => { view = render(<RegisteredScreens route={route} address={address(path)} fallback={null} />); });
  return { go: async (path: string) => { await act(async () => view.rerender(<RegisteredScreens route={route} address={address(path)} fallback={null} />)); } };
}
it('retains the board list through legacy entry, Task selection and foreign sources, but isolates project drafts', async () => {
  const user = userEvent.setup(), f = await mount('board', '/?view=status&project=A');
  const field = screen.getByRole('textbox'); await user.type(field, 'board draft'); (field as HTMLTextAreaElement).setSelectionRange(1, 5);
  for (const path of ['/task/G-1/T-1?from=tasks&project=A&source=A', '/task/G-2/T-1?from=tasks&project=A&source=B', '/tasks?project=A']) {
    await f.go(path); expect(screen.getByRole('textbox')).toBe(field); expect((field as HTMLTextAreaElement).value).toBe('board draft');
    expect((field as HTMLTextAreaElement).selectionStart).toBe(1); expect((field as HTMLTextAreaElement).selectionEnd).toBe(5);
  }
  await f.go('/tasks?project=B'); const other = screen.getByRole('textbox'); expect(other).not.toBe(field);
  expect((other as HTMLTextAreaElement).value).toBe(''); await user.type(other, 'other project');
  await f.go('/tasks?project=A'); expect(screen.getByRole('textbox')).toBe(field); expect((field as HTMLTextAreaElement).value).toBe('board draft');
});
it.each(['detail', 'design'])('preserves %s target and source draft isolation', async name => {
  const user = userEvent.setup(), f = await mount(name, '/task/G-1/T-1?project=A&source=A');
  const a = screen.getByRole('textbox'); await user.type(a, 'Task A');
  await f.go('/task/G-1/T-2?project=A&source=A'); const b = screen.getByRole('textbox');
  expect(b).not.toBe(a); expect((b as HTMLTextAreaElement).value).toBe(''); await user.type(b, 'Task B');
  await f.go('/task/G-1/T-1?project=A&source=B'); expect(screen.getByRole('textbox')).not.toBe(a);
  await f.go('/task/G-1/T-1?project=A&source=A'); expect(screen.getByRole('textbox')).toBe(a); expect((a as HTMLTextAreaElement).value).toBe('Task A');
});

it('evicts the least-recently-used clean hidden screens once maxRetained is exceeded', async () => {
  const mounts = new Map<string, number>();
  function Tracked({ address: current }: { address: ReturnType<typeof address> }) {
    const id = current.taskId ?? current.path;
    useState(() => {
      mounts.set(id, (mounts.get(id) ?? 0) + 1);
      return id;
    });
    return <div data-reload-clean=""><input aria-label={`filter-${id}`} /></div>;
  }
  const route: Route = { name: 'detail', paths: [/.*/], Screen: Tracked };
  let view!: ReturnType<typeof render>;
  const go = async (path: string) => {
    await act(async () => view.rerender(<RegisteredScreens route={route} address={address(path)} fallback={null} maxRetained={2} />));
  };
  await act(async () => { view = render(<RegisteredScreens route={route} address={address('/task/G-1/T-1?project=A')} fallback={null} maxRetained={2} />); });
  const user = userEvent.setup();
  // Inputs inside data-reload-clean do not pin clean screens.
  await user.type(screen.getByLabelText('filter-T-1'), 'search');
  await go('/task/G-1/T-2?project=A');
  // Revisiting T-1 refreshes its LRU recency so T-2 becomes the oldest clean entry.
  await go('/task/G-1/T-1?project=A');
  await go('/task/G-1/T-3?project=A');
  expect(mounts.get('T-1')).toBe(1);
  expect(mounts.get('T-2')).toBe(1);
  // T-1 stayed mounted; T-2 was evicted and remounts on revisit.
  await go('/task/G-1/T-1?project=A');
  expect(mounts.get('T-1')).toBe(1);
  await go('/task/G-1/T-2?project=A');
  expect(mounts.get('T-2')).toBe(2);
  await act(async () => view.unmount());
});

it('protects hidden screens with DOM or nested useReloadDraft edits from LRU eviction until clean', async () => {
  const user = userEvent.setup();
  const mounts = new Map<string, number>();
  function NestedDraft({ id }: { id: string }) {
    const [text, setText] = useState('');
    useReloadDraft(() => text !== '');
    return <div data-reload-clean="">
      <input aria-label={`react-draft-${id}`} value={text} onChange={e => setText(e.target.value)} />
    </div>;
  }
  function MixedScreen({ address: current }: { address: ReturnType<typeof address> }) {
    const id = current.taskId ?? current.path;
    useState(() => {
      mounts.set(id, (mounts.get(id) ?? 0) + 1);
      return id;
    });
    return <>
      <textarea aria-label={`dom-draft-${id}`} />
      <ReloadActivity mode="visible"><NestedDraft id={id} /></ReloadActivity>
    </>;
  }
  const route: Route = { name: 'detail', paths: [/.*/], Screen: MixedScreen };
  let view!: ReturnType<typeof render>;
  const go = async (path: string) => {
    await act(async () => view.rerender(<RegisteredScreens route={route} address={address(path)} fallback={null} maxRetained={2} />));
  };
  await act(async () => { view = render(<RegisteredScreens route={route} address={address('/task/G-1/T-1?project=A')} fallback={null} maxRetained={2} />); });
  await user.type(screen.getByLabelText('dom-draft-T-1'), 'unsaved dom edit');

  await go('/task/G-1/T-2?project=A');
  await user.type(screen.getByLabelText('react-draft-T-2'), 'unsaved react draft');

  // Both T-1 (DOM draft) and T-2 (nested useReloadDraft) must survive even past maxRetained=2.
  await go('/task/G-1/T-3?project=A');
  await go('/task/G-1/T-4?project=A');
  expect(mounts.get('T-3')).toBe(1);
  // T-3 was clean and evicted when T-4 arrived; revisiting T-3 remounts it.
  await go('/task/G-1/T-3?project=A');
  expect(mounts.get('T-3')).toBe(2);

  // T-1 and T-2 retained their mounted DOM and React drafts intact.
  await go('/task/G-1/T-1?project=A');
  expect(mounts.get('T-1')).toBe(1);
  expect((screen.getByLabelText('dom-draft-T-1') as HTMLTextAreaElement).value).toBe('unsaved dom edit');
  await go('/task/G-1/T-2?project=A');
  expect(mounts.get('T-2')).toBe(1);
  expect((screen.getByLabelText('react-draft-T-2') as HTMLInputElement).value).toBe('unsaved react draft');

  // Clearing T-2's draft makes it eligible for eviction on later navigation.
  await user.clear(screen.getByLabelText('react-draft-T-2'));
  await go('/task/G-1/T-5?project=A');
  await go('/task/G-1/T-6?project=A');
  await go('/task/G-1/T-2?project=A');
  expect(mounts.get('T-2')).toBe(2);
  await act(async () => view.unmount());
});

it('caps clean retained screens by default at MAX_RETAINED_SCREENS', async () => {
  function Plain({ address: current }: { address: ReturnType<typeof address> }) {
    return <main>{current.taskId}</main>;
  }
  const route: Route = { name: 'detail', paths: [/.*/], Screen: Plain };
  let view!: ReturnType<typeof render>;
  await act(async () => { view = render(<RegisteredScreens route={route} address={address('/task/G-1/T-1?project=A')} fallback={null} />); });
  for (let i = 2; i <= MAX_RETAINED_SCREENS + 4; i++) {
    await act(async () => view.rerender(<RegisteredScreens route={route} address={address(`/task/G-1/T-${i}?project=A`)} fallback={null} />));
  }
  expect(view.container.querySelectorAll('.shell-screen').length).toBe(MAX_RETAINED_SCREENS);
  await act(async () => view.unmount());
});
