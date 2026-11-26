import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, expect, it } from 'vitest';
import { PanelLayout } from './PanelLayout';
import { clampShare } from './panel-sizing';

function Fixture({ title = 'Task title' }: { title?: string }) {
  const [open, setOpen] = useState(false);
  return <PanelLayout memoryKey="A/tasks" onClose={() => setOpen(false)} detail={open ? {
    id: 'g/t', title, children: <label>Instruction<input /></label>,
  } : undefined}>
    <button onClick={() => setOpen(true)}>Open Task</button>
  </PanelLayout>;
}
afterEach(() => localStorage.clear());

it('opens a covering panel, expands its title and returns focus while retaining a draft', async () => {
  const user = userEvent.setup();
  const mounted = render(<Fixture />);
  const opener = screen.getByRole('button', { name: 'Open Task' });
  await user.click(opener);
  expect(screen.getByRole('heading', { name: 'Task title' })).toBe(document.activeElement);
  expect(opener.closest('[inert]')).toBeTruthy();
  const title = screen.getByRole('button', { name: 'Task title' });
  await user.click(title);
  expect(title.getAttribute('aria-expanded')).toBe('true');
  await user.keyboard('{Enter}');
  expect(title.getAttribute('aria-expanded')).toBe('false');
  const instruction = screen.getByRole('textbox');
  await user.type(instruction, 'keep this draft');
  mounted.rerender(<Fixture title="Streamed title" />);
  expect(screen.getByRole('textbox')).toBe(instruction);
  expect((instruction as HTMLInputElement).value).toBe('keep this draft');
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  expect(document.activeElement).toBe(opener);
  expect(opener.closest('[inert]')).toBeNull();
  await user.click(opener);
  expect(screen.getByRole('textbox')).toBe(instruction);
  expect((instruction as HTMLInputElement).value).toBe('keep this draft');
});

it('sizes a split panel by keyboard and pointer, clamps limits and remembers the target width', async () => {
  // happy-dom has no layout engine. Supply only its browser measurement boundary.
  const original = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width: 1200, height: 800 });
  try {
    const user = userEvent.setup();
    render(<Fixture />);
    await user.click(screen.getByRole('button', { name: 'Open Task' }));
    let handle = screen.getByRole('separator', { name: '상세 패널' });
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });
    expect(Number(handle.getAttribute('aria-valuenow'))).toBe(51);
    fireEvent.keyDown(handle, { key: 'Home' });
    expect(Number(handle.getAttribute('aria-valuenow'))).toBe(35);
    fireEvent.keyDown(handle, { key: 'End' });
    expect(Number(handle.getAttribute('aria-valuenow'))).toBe(60);
    Object.assign(handle, { setPointerCapture() {} });
    fireEvent.pointerDown(handle, { button: 0, pointerId: 1, clientX: 600 });
    fireEvent.pointerMove(handle, { pointerId: 1, clientX: 720 });
    expect(Number(handle.getAttribute('aria-valuenow'))).toBe(50);
    fireEvent.pointerCancel(handle, { pointerId: 1 });
    expect(Number(handle.getAttribute('aria-valuenow'))).toBe(60);
    await user.click(screen.getByRole('button', { name: '확대' }));
    expect(screen.queryByRole('separator')).toBeNull();
    await user.click(screen.getByRole('button', { name: '축소' }));
    handle = screen.getByRole('separator');
    expect(Number(handle.getAttribute('aria-valuenow'))).toBe(60);
    await user.click(screen.getByRole('button', { name: '닫기' }));
    await user.click(screen.getByRole('button', { name: 'Open Task' }));
    expect(Number(screen.getByRole('separator').getAttribute('aria-valuenow'))).toBe(60);
  } finally { HTMLDivElement.prototype.getBoundingClientRect = original; }
});

it.each([[800, 50, 100], [900, 50, 420 / 900 * 100], [1200, 75, 60], [2000, 10, 35]])(
  'honors both panes before the preferred share at width %i', (width, preferred, expected) => {
    expect(clampShare(preferred, width)).toBeCloseTo(expected);
  },
);

it.each(['valid', 'missing', 'hidden', 'inert', 'disconnected', 'absent'] as const)('prioritizes only a usable explicit return policy over later list focus (%s)', async policy => {
  const rect = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width: 1200, height: 800 });
  function PolicyFixture() {
    const [open, setOpen] = useState(false);
    const target = () => policy === 'missing' ? null : policy === 'disconnected' ? document.createElement('button') : document.getElementById('explicit-row');
    return <PanelLayout memoryKey="policy" returnFocus={policy === 'absent' ? undefined : target}
      onClose={() => setOpen(false)} detail={open ? { id: 'one', title: 'Details', children: 'Body' } : undefined}>
      <button id="explicit-row" hidden={policy === 'hidden'} inert={policy === 'inert'}>Original target</button>
      <button onClick={() => setOpen(true)}>Open</button><button>Later list focus</button>
    </PanelLayout>;
  }
  try {
    render(<PolicyFixture />); const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Open' }));
    const later = screen.getByRole('button', { name: 'Later list focus' }); later.focus();
    await user.click(screen.getByRole('button', { name: '닫기' }));
    expect(document.activeElement).toBe(policy === 'valid' ? screen.getByRole('button', { name: 'Original target' }) : later);
  } finally { HTMLDivElement.prototype.getBoundingClientRect = rect; }
});
it('returns to a surviving row when a live update replaced the opener', async () => {
  function Replacement() {
    const [open, setOpen] = useState(false);
    return <PanelLayout memoryKey="B/projects" onClose={() => setOpen(false)}
      returnFocus={() => document.getElementById('current-row')}
      detail={open ? { id: 'B', title: 'Beta', children: 'Details' } : undefined}>
      <button key={String(open)} id="current-row" onClick={() => setOpen(true)}>Open Beta</button>
    </PanelLayout>;
  }
  render(<Replacement />);
  const user = userEvent.setup();
  const original = screen.getByRole('button', { name: 'Open Beta' });
  await user.click(original);
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  await act(async () => {});
  expect(original.isConnected).toBe(false);
  expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Open Beta' }));
});

it('supports custom-header panels with keepListFocus, per-panel expand, and split-vs-overlay return to priority', async () => {
  const originalRect = HTMLDivElement.prototype.getBoundingClientRect;
  const originalObserver = globalThis.ResizeObserver;
  let width = 1200;
  const listeners = new Set<() => void>();
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width, height: 800 });
  globalThis.ResizeObserver = class {
    #cb: () => void;
    constructor(cb: ResizeObserverCallback) { this.#cb = () => cb([], this as unknown as ResizeObserver); }
    observe() { listeners.add(this.#cb); }
    unobserve() {}
    disconnect() { listeners.delete(this.#cb); }
  } as unknown as typeof ResizeObserver;
  function CustomFixture() {
    const [priority, setPriority] = useState(true);
    const [task, setTask] = useState('');
    const detail = task ? {
      id: 'task', focusKey: task, title: 'Task 상세', keepListFocus: true,
      returnFocus: () => document.getElementById(`row-${task}`),
      render: ({ canExpand, expanded, onExpand, onClose }: { canExpand: boolean; expanded: boolean; onExpand: () => void; onClose: () => void }) => (
        <section aria-label="Task 상세">
          <h2 tabIndex={-1} data-layout-focus="panel-title">Detail {task}</h2>
          {canExpand && <button onClick={onExpand}>{expanded ? '축소' : '확대'}</button>}
          <button onClick={onClose}>{canExpand ? '닫기' : '뒤로'}</button>
        </section>
      ),
    } : priority ? { id: 'priority', title: '우선순위', children: <p>Priority body</p> } : undefined;
    return <PanelLayout memoryKey="board" detail={detail} onClose={() => (task ? setTask('') : setPriority(false))}>
      <button id="row-a" onClick={() => setTask(current => (current === 'a' ? '' : 'a'))}>Row A</button>
      <button id="row-b" onClick={() => setTask(current => (current === 'b' ? '' : 'b'))}>Row B</button>
    </PanelLayout>;
  }
  try {
    const user = userEvent.setup();
    render(<CustomFixture />);
    expect(screen.getByRole('heading', { name: '우선순위' })).toBeTruthy();
    const rowA = screen.getByRole('button', { name: 'Row A' });
    await user.click(rowA);
    // Split view keeps list focus so repeated activation can toggle the same row.
    expect(screen.getByRole('heading', { name: 'Detail a' })).toBeTruthy();
    expect(document.activeElement).toBe(rowA);
    // Expanding makes the list inert; collapsing restores it; closing returns to the row while priority returns beside it.
    await user.click(screen.getByRole('button', { name: '확대' }));
    expect(rowA.closest('[inert]')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '축소' }));
    expect(rowA.closest('[inert]')).toBeNull();
    await user.click(screen.getByRole('button', { name: '닫기' }));
    expect(screen.getByRole('heading', { name: '우선순위' })).toBeTruthy();
    expect(document.activeElement).toBe(rowA);
    // Expanding priority and opening/closing a Task at narrow width restores priority with heading focus.
    await user.click(screen.getByRole('button', { name: '확대' }));
    expect(rowA.closest('[inert]')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '축소' }));
    width = 800;
    await act(async () => { for (const notify of listeners) notify(); });
    await user.click(rowA);
    expect(screen.getByRole('button', { name: '뒤로' })).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '뒤로' }));
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: '우선순위' }));
  } finally {
    HTMLDivElement.prototype.getBoundingClientRect = originalRect;
    globalThis.ResizeObserver = originalObserver;
  }
});

it('preserves list scroll offsets across overlay expand/collapse without reading occluded offsets and resets on listScope change', async () => {
  const originalRect = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width: 1200, height: 800 });
  const scrollTopDesc = Object.getOwnPropertyDescriptor(Element.prototype, 'scrollTop');
  const scrollLeftDesc = Object.getOwnPropertyDescriptor(Element.prototype, 'scrollLeft');
  let occludedReads = 0;
  function ScrollFixture() {
    const [open, setOpen] = useState(true);
    const [scope, setScope] = useState('page-1');
    return <PanelLayout memoryKey="overlay-scroll" listScope={scope} onClose={() => setOpen(false)}
      detail={open ? { id: 'task', title: 'Task 상세', children: <button onClick={() => setScope('page-2')}>Next scope</button> } : undefined}>
      <div className="table-scroll" data-testid="table-scroll">Rows</div>
    </PanelLayout>;
  }
  try {
    const user = userEvent.setup();
    render(<ScrollFixture />);
    const tableScroll = screen.getByTestId('table-scroll');
    const list = tableScroll.closest<HTMLElement>('.shell-panel-list')!;
    list.scrollTop = 193;
    tableScroll.scrollLeft = 137;
    const isOccluded = (el: Element) => Boolean(el.closest('.shell-panel-list[inert]'));
    for (const [name, desc] of [['scrollTop', scrollTopDesc], ['scrollLeft', scrollLeftDesc]] as const) {
      if (!desc) continue;
      Object.defineProperty(Element.prototype, name, {
        ...desc,
        get() {
          if (isOccluded(this as Element)) { occludedReads++; return 0; }
          return desc.get!.call(this);
        },
        set(value: number) {
          if (!isOccluded(this as Element)) desc.set!.call(this, value);
        },
      });
    }
    await user.click(screen.getByRole('button', { name: '확대' }));
    expect(list.hasAttribute('inert')).toBe(true);
    // Simulate a browser resetting scroll offsets while hidden by Activity.
    scrollTopDesc?.set?.call(list, 0);
    scrollLeftDesc?.set?.call(tableScroll, 0);
    await user.click(screen.getByRole('button', { name: '축소' }));
    expect(occludedReads).toBe(0);
    expect(list.scrollTop).toBe(193);
    expect(tableScroll.scrollLeft).toBe(137);

    // Changing listScope while overlaid clears the old page's saved scroll position.
    await user.click(screen.getByRole('button', { name: '확대' }));
    scrollTopDesc?.set?.call(list, 0);
    await user.click(screen.getByRole('button', { name: 'Next scope' }));
    await user.click(screen.getByRole('button', { name: '축소' }));
    expect(list.scrollTop).toBe(0);
    expect(occludedReads).toBe(0);
  } finally {
    HTMLDivElement.prototype.getBoundingClientRect = originalRect;
    if (scrollTopDesc) Object.defineProperty(Element.prototype, 'scrollTop', scrollTopDesc);
    if (scrollLeftDesc) Object.defineProperty(Element.prototype, 'scrollLeft', scrollLeftDesc);
  }
});
