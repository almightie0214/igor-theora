import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, expect, it } from 'vitest';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import { HeaderServices } from '../header/HeaderServices';
import { PanelLayout } from './PanelLayout';
import { Shell } from './Shell';
import { LayoutFocus } from './LayoutFocus';

function panelMeasurement() {
  const originalRect = HTMLDivElement.prototype.getBoundingClientRect;
  const originalObserver = globalThis.ResizeObserver;
  const observers = new Set<Measurement>();
  let width = 1200;
  class Measurement implements ResizeObserver {
    constructor(readonly callback: ResizeObserverCallback) { observers.add(this); }
    observe() {}
    unobserve() {}
    disconnect() { observers.delete(this); }
  }
  globalThis.ResizeObserver = Measurement;
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width, height: 800 });
  return {
    async resize(next: number) {
      await act(async () => { width = next; observers.forEach(observer => observer.callback([], observer)); });
    },
    restore() { HTMLDivElement.prototype.getBoundingClientRect = originalRect; globalThis.ResizeObserver = originalObserver; },
  };
}
function PanelFixture() {
  const [open, setOpen] = useState(false);
  return <PanelLayout memoryKey="layout-focus" onClose={() => setOpen(false)} detail={open ? {
    id: 'g/t', title: 'Task title', children: <label>Detail draft<input /></label>,
  } : undefined}>
    <label>List draft<input /></label><button onClick={() => setOpen(true)}>Open Task</button>
  </PanelLayout>;
}

it.each([
  ['list input', 'textbox', 'List draft', 'heading', 'Task title'],
  ['resizer', 'separator', '상세 패널', 'heading', 'Task title'],
  ['expand', 'button', '확대', 'heading', 'Task title'],
  ['close', 'button', '닫기', 'button', '뒤로'],
])('hands %s focus to a visible panel target when the split becomes covered', async (_, role, name, nextRole, nextName) => {
  const measurement = panelMeasurement();
  try {
    const mounted = render(<PanelFixture />);
    await userEvent.setup().click(screen.getByRole('button', { name: 'Open Task' }));
    await act(async () => screen.getByRole(role, { name }).focus());
    await measurement.resize(800);
    expect(document.activeElement).toBe(screen.getByRole(nextRole, { name: nextName }));
    if (name === '닫기') {
      await measurement.resize(1200);
      expect(document.activeElement).toBe(screen.getByRole('button', { name: '닫기' }));
    }
    mounted.unmount();
  } finally { measurement.restore(); }
});

it('hands the removed reading title to its heading, without disturbing a visible editor in either direction', async () => {
  const measurement = panelMeasurement();
  try {
    await measurement.resize(800);
    const mounted = render(<PanelFixture />);
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Open Task' }));
    await user.click(screen.getByRole('button', { name: 'Task title' }));
    await measurement.resize(1200);
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: 'Task title' }));
    const input = screen.getByRole('textbox', { name: 'Detail draft' }) as HTMLInputElement;
    await user.type(input, 'unsent'); input.setSelectionRange(1, 4, 'backward');
    let focusEvents = 0; input.addEventListener('focus', () => { focusEvents++; });
    await measurement.resize(800); await measurement.resize(1200);
    expect(document.activeElement).toBe(input); expect(input.value).toBe('unsent');
    expect([input.selectionStart, input.selectionEnd, input.selectionDirection]).toEqual([1, 4, 'backward']);
    expect(focusEvents).toBe(0);
    mounted.unmount();
  } finally { measurement.restore(); }
});

it('returns to the visible list when a directly opened detail has no opener', async () => {
  function DirectPanel() {
    const [open, setOpen] = useState(true);
    return <PanelLayout memoryKey="direct" onClose={() => setOpen(false)}
      detail={open ? { id: 'g/t', title: 'Direct detail', children: 'Detail content' } : undefined}>
      <p>List content</p>
    </PanelLayout>;
  }
  render(<DirectPanel />);
  await userEvent.setup().click(screen.getByRole('button', { name: '뒤로' }));
  expect(document.activeElement).not.toBe(document.body);
  expect(document.activeElement?.contains(screen.getByText('List content'))).toBe(true);
});

function DelayedLayout({ mode, blocked, hidden = false }: { mode: number; blocked: boolean; hidden?: boolean }) {
  return <><button>Outside</button><div inert={blocked} hidden={hidden}>
    <LayoutFocus mode={String(mode)} resolve={(_, root) => root.querySelector('input')}>
      {mode ? <input key={mode} aria-label={`Target ${mode}`} /> : <button>Original</button>}
    </LayoutFocus>
  </div></>;
}

it.each(['ready', 'hidden', 'outside', 'latest'])('waits for visible handoff without stale focus after %s', async action => {
  const mounted = render(<DelayedLayout mode={0} blocked={false} />);
  await act(async () => screen.getByRole('button', { name: 'Original' }).focus());
  await act(async () => mounted.rerender(<DelayedLayout mode={1} blocked />));
  expect(document.activeElement).toBe(document.body);
  let mode = 1;
  if (action === 'hidden') await act(async () => mounted.rerender(<DelayedLayout mode={mode} blocked hidden />));
  if (action === 'outside') await act(async () => screen.getByRole('button', { name: 'Outside' }).focus());
  if (action === 'latest') {
    mode = 2;
    await act(async () => mounted.rerender(<DelayedLayout mode={mode} blocked />));
  }
  await act(async () => mounted.rerender(<DelayedLayout mode={mode} blocked={false} />));
  const target = screen.getByRole('textbox', { name: `Target ${mode}` });
  if (action === 'ready' || action === 'latest') expect(document.activeElement).toBe(target);
  else expect(document.activeElement).not.toBe(target);
});

const initialWidth = window.innerWidth;
async function resizeShell(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
afterEach(async () => { await resizeShell(initialWidth); localStorage.clear(); });

it('hands sidebar and drawer navigation controls to visible equivalents across collapse and width transitions', async () => {
  await resizeShell(1200);
  render(<Shell><main /></Shell>);
  const user = userEvent.setup();
  await act(async () => screen.getByRole('link', { name: 'Task' }).focus());
  await resizeShell(390);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '탐색 열기' }));
  await resizeShell(1200);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '사이드바 접기' }));

  // Collapsing and expanding preserves matching link focus and hands removed brand/attention to the other / link.
  await act(async () => screen.getByRole('link', { name: 'Theora' }).focus());
  await user.click(screen.getByRole('button', { name: '사이드바 접기' }));
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '사이드바 펼치기' }));
  await act(async () => screen.getByRole('link', { name: '답이 필요함' }).focus());
  await resizeShell(390);
  expect(document.activeElement).toBe(screen.getByRole('link', { name: 'Theora' }));
  await resizeShell(900);
  expect(document.activeElement).toBe(screen.getByRole('link', { name: '답이 필요함' }));
});

it('hands a drawer navigation item to the sidebar and leaves a visible input untouched on width round trips', async () => {
  await resizeShell(390);
  render(<Shell><label>Message<input /></label></Shell>);
  // happy-dom initializes a MediaQueryList listener's baseline on its first resize.
  await resizeShell(390);
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '탐색 열기' }));
  const drawerTask = await screen.findByRole('link', { name: 'Task' });
  await act(async () => drawerTask.focus());
  await resizeShell(1200);
  expect(document.activeElement).toBe(screen.getByRole('link', { name: 'Task' }));
  const input = screen.getByRole('textbox') as HTMLInputElement;
  await user.type(input, 'draft'); input.setSelectionRange(1, 3, 'backward');
  let focused = 0; input.addEventListener('focus', () => { focused++; });
  await resizeShell(390); await resizeShell(1200);
  expect(document.activeElement).toBe(input); expect(input.value).toBe('draft');
  expect([input.selectionStart, input.selectionEnd, input.selectionDirection]).toEqual([1, 3, 'backward']);
  expect(focused).toBe(0);
});

it('hands focus on the SideNavHeading project menu button across phone drawer, 1440-900-1440 resizes, and collapse transitions', async () => {
  await resizeShell(390);
  const api = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: { project: { name: 'Alpha' } } }] });
  render(
    <ConsoleDataProvider store={store}>
      <HeaderServices>
        <Shell><main /></Shell>
      </HeaderServices>
    </ConsoleDataProvider>,
  );
  await resizeShell(390);
  const user = userEvent.setup();
  const projectMenuName = /^Theora, (?:Open menu|메뉴 열기)$/;
  await user.click(screen.getByRole('button', { name: '탐색 열기' }));
  const drawer = await screen.findByRole('dialog', { name: '탐색' });
  const drawerProject = within(drawer).getByRole('button', { name: projectMenuName });
  await act(async () => drawerProject.focus());
  expect(document.activeElement).toBe(drawerProject);

  await resizeShell(900);
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const sidebarProject = within(nav).getByRole('button', { name: projectMenuName });
  expect(document.activeElement).toBe(sidebarProject);

  await resizeShell(1440);
  expect(document.activeElement).toBe(within(nav).getByRole('button', { name: projectMenuName }));
  await resizeShell(900);
  expect(document.activeElement).toBe(within(nav).getByRole('button', { name: projectMenuName }));
  await resizeShell(1440);
  expect(document.activeElement).toBe(within(nav).getByRole('button', { name: projectMenuName }));

  await act(async () => within(nav).getByRole('button', { name: projectMenuName }).focus());
  await user.click(within(nav).getByRole('button', { name: '사이드바 접기' }));
  expect(document.activeElement).not.toBe(document.body);
  expect(nav.contains(document.activeElement)).toBe(true);
  await user.click(within(nav).getByRole('button', { name: '사이드바 펼치기' }));
  expect(document.activeElement).not.toBe(document.body);
  expect(nav.contains(document.activeElement)).toBe(true);

  await act(async () => within(nav).getByRole('button', { name: projectMenuName }).focus());
  await resizeShell(390);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '탐색 열기' }));
});
