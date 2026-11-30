import { DropdownMenu } from '@astryxdesign/core/DropdownMenu';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { DataTable } from '../parts/table';
import { Markdown } from '../parts/surfaces';
import { installPull } from './pull';
import { deferred } from '../data/test-helpers';

const originalMedia = window.matchMedia, originalWidth = window.innerWidth;
const originalViewport = Object.getOwnPropertyDescriptor(window, 'visualViewport');
let coarseMatch = true;
beforeEach(() => {
  coarseMatch = true;
  window.innerWidth = 390;
  window.matchMedia = query => {
    const media = originalMedia.call(window, query);
    Object.defineProperty(media, 'matches', { value: coarseMatch });
    return media;
  };
});
afterEach(() => {
  cleanup();
  window.getSelection()?.removeAllRanges();
  window.matchMedia = originalMedia;
  window.innerWidth = originalWidth;
  if (originalViewport) Object.defineProperty(window, 'visualViewport', originalViewport);
  else delete (window as { visualViewport?: VisualViewport }).visualViewport;
});
function touch(target: HTMLElement, type: string, x = 100, y = 100, id = 1, extras = {}) {
  const contact = { identifier: id, clientX: x, clientY: y };
  const event = new TouchEvent(type, { bubbles: true, cancelable: true,
    touches: type === 'touchend' || type === 'touchcancel' ? [] : [contact as Touch], changedTouches: [contact as Touch], ...extras });
  fireEvent(target, event); return event;
}
function mount(leave?: (signal: AbortSignal) => Promise<void>) {
  const view = render(<div><div><p>본문</p><button>native</button><img alt="photo" /><input aria-label="editor" /></div></div>);
  const root = view.container.firstElementChild as HTMLElement, target = root.querySelector('p')!;
  let reloads = 0; const phases: (string | null)[] = [];
  const stop = installPull(root, phase => phases.push(phase), leave ?? (async () => { reloads++; }), () => false);
  return { root, target, phases, stop, reloads: () => reloads };
}
it('owns downward movement only and reloads once on release despite stopped bubbling', async () => {
  const f = mount(), before = location.href;
  try {
    f.target.addEventListener('touchmove', event => event.stopPropagation());
    expect(touch(f.target, 'touchstart').defaultPrevented).toBe(false);
    expect(touch(f.target, 'touchmove', 100, 103).defaultPrevented).toBe(false);
    expect(touch(f.target, 'touchmove', 100, 150).defaultPrevented).toBe(true); expect(f.phases.at(-1)).toBe('pull');
    touch(f.target, 'touchmove', 100, 200); expect(f.phases.at(-1)).toBe('ready'); expect(f.reloads()).toBe(0);
    await act(async () => { touch(f.target, 'touchend', 100, 188); touch(f.target, 'touchend', 100, 188); });
    expect(f.reloads()).toBe(1); expect(location.href).toBe(before);
  } finally { f.stop(); }
});
it.each(['short', 'retreat', 'horizontal', 'upward', 'cancel', 'second', 'native', 'image', 'scrolled', 'removed', 'hidden', 'inert', 'navigate', 'surface'])(
  'does not reload after %s input and accepts the next independent gesture', async mode => {
    const f = mount();
    try {
      const target = mode === 'native' ? f.root.querySelector('button')! : mode === 'image' ? f.root.querySelector('img')! : f.target;
      if (mode === 'scrolled') f.target.parentElement!.scrollTop = 20;
      touch(target, 'touchstart'); touch(target, 'touchmove', mode === 'horizontal' ? 220 : 100, mode === 'upward' ? 70 : mode === 'horizontal' ? 105 : 210);
      if (mode === 'cancel') touch(target, 'touchcancel');
      if (mode === 'second') touch(target, 'touchstart', 100, 200, 2);
      if (mode === 'removed') f.target.remove();
      if (mode === 'hidden') f.target.hidden = true;
      if (mode === 'inert') f.root.inert = true;
      if (mode === 'navigate') window.dispatchEvent(new Event('theora:navigate'));
      const surface = document.createElement('div');
      if (mode === 'surface') { surface.setAttribute('role', 'dialog'); document.body.append(surface); }
      await act(async () => { touch(target, 'touchend', 100, mode === 'short' ? 187 : mode === 'retreat' ? 120 : 210); }); expect(f.reloads()).toBe(0);
      surface.remove(); f.root.inert = false; f.target.hidden = false;
      if (!f.target.isConnected) f.root.append(f.target);
      f.target.parentElement!.scrollTop = 0;
      await act(async () => { touch(f.target, 'touchstart'); touch(f.target, 'touchmove', 100, 210); touch(f.target, 'touchend', 100, 210); }); expect(f.reloads()).toBe(1);
    } finally { f.stop(); }
  });
it('aborts pending settlement on navigation and blocks duplicate pulls', async () => {
  const idle = deferred<void>(); let signal: AbortSignal | undefined, calls = 0;
  const f = mount(async value => { signal = value; calls++; await idle.promise; });
  try {
    const pull = () => { touch(f.target, 'touchstart'); touch(f.target, 'touchmove', 100, 210); touch(f.target, 'touchend', 100, 210); };
    pull(); pull(); expect(calls).toBe(1); window.dispatchEvent(new Event('popstate')); expect(signal?.aborted).toBe(true);
    await act(async () => idle.resolve()); expect(f.phases.at(-1)).toBe(null);
  } finally { f.stop(); }
});

it('does not start inside table column resizers, markdown resizers, attachment chips, order handles or draggable targets', async () => {
  const view = render(<div>
    <p data-testid="body">본문</p>
    <DataTable widthKey="pull-test" room="name" saved={['id']} label="Pull" items={[{ id: '1', value: { id: '1', name: 'One' }, textValue: 'One' }]}
      columns={[
        { id: 'id', label: 'ID', minWidth: 80, width: 100, render: item => item.id },
        { id: 'name', label: 'Name', minWidth: 120, render: item => item.name },
      ]} />
    <Markdown text={'| A | B |\n|---|---|\n| 1 | 2 |'} />
    <span className="chat-file"><span data-testid="chip-child">notes.txt</span></span>
    <div draggable="true"><span data-testid="drag-child">drag item</span></div>
    <button type="button" aria-label="순서 이동"><span data-testid="order-child">grip</span></button>
    <div role="separator" data-testid="panel-sep" />
  </div>);
  const root = view.container.firstElementChild as HTMLElement;
  const body = view.getByTestId('body');
  let reloads = 0;
  const stop = installPull(root, () => {}, async () => { reloads++; }, () => false);
  try {
    const blocked = [
      root.querySelector<HTMLElement>('.table-resizer')!,
      root.querySelector<HTMLElement>('.table-resize-boundary')!,
      root.querySelector<HTMLElement>('.surface-markdown-resizer')!,
      view.getByTestId('chip-child'),
      view.getByTestId('drag-child'),
      view.getByTestId('order-child'),
      view.getByTestId('panel-sep'),
    ];
    for (const target of blocked) {
      expect(target).toBeTruthy();
      touch(target, 'touchstart');
      const move = touch(target, 'touchmove', 100, 220);
      expect(move.defaultPrevented).toBe(false);
      await act(async () => { touch(target, 'touchend', 100, 220); });
      expect(reloads).toBe(0);
    }
    await act(async () => { touch(body, 'touchstart'); touch(body, 'touchmove', 100, 220); touch(body, 'touchend', 100, 220); });
    expect(reloads).toBe(1);
  } finally { stop(); }
});

it.each(['selection', 'editor', 'pc-width', 'fine-pointer', 'zoomed', 'noncancelable'] as const)(
  'does not start or reload when %s blocks pull and accepts the next valid gesture', async mode => {
    const f = mount();
    try {
      const editor = f.root.querySelector<HTMLInputElement>('input')!;
      if (mode === 'selection') {
        const range = document.createRange();
        range.selectNodeContents(f.target.firstChild!);
        const selection = window.getSelection()!;
        selection.removeAllRanges();
        selection.addRange(range);
      }
      if (mode === 'editor') editor.focus();
      if (mode === 'pc-width') window.innerWidth = 1200;
      if (mode === 'fine-pointer') {
        f.stop();
        coarseMatch = false;
        const stopFine = installPull(f.root, () => {}, async () => { throw new Error('must not reload on fine pointer'); }, () => false);
        try {
          touch(f.target, 'touchstart');
          expect(touch(f.target, 'touchmove', 100, 220).defaultPrevented).toBe(false);
          await act(async () => { touch(f.target, 'touchend', 100, 220); });
        } finally { stopFine(); }
        return;
      }
      if (mode === 'zoomed') {
        Object.defineProperty(window, 'visualViewport', { configurable: true, value: { scale: 2, addEventListener() {}, removeEventListener() {} } });
      }
      touch(f.target, 'touchstart');
      const move = touch(f.target, 'touchmove', 100, 220, 1, mode === 'noncancelable' ? { cancelable: false } : {});
      expect(move.defaultPrevented).toBe(false);
      await act(async () => { touch(f.target, 'touchend', 100, 220); });
      expect(f.reloads()).toBe(0);

      window.getSelection()?.removeAllRanges();
      editor.blur();
      window.innerWidth = 390;
      if (originalViewport) Object.defineProperty(window, 'visualViewport', originalViewport);
      else delete (window as { visualViewport?: VisualViewport }).visualViewport;
      await act(async () => { touch(f.target, 'touchstart'); touch(f.target, 'touchmove', 100, 220); touch(f.target, 'touchend', 100, 220); });
      expect(f.reloads()).toBe(1);
    } finally { f.stop(); }
  });

it('allows pull with a closed mounted Astryx DropdownMenu, blocks/cancels when open or alongside another open surface, and resumes after close', async () => {
  const menuView = render(
    <DropdownMenu
      button={{ label: '프로젝트' }}
      items={[{ id: 'a', label: 'Alpha', onClick: () => {} }]}
    />,
  );
  const f = mount();
  const dialog = document.createElement('div');
  dialog.setAttribute('role', 'dialog');
  const pullOnce = async () => {
    await act(async () => {
      touch(f.target, 'touchstart');
      touch(f.target, 'touchmove', 100, 210);
      touch(f.target, 'touchend', 100, 210);
    });
  };
  try {
    expect(menuView.container.querySelector('[popover] [role="menu"]')).toBeTruthy();
    await pullOnce();
    expect(f.reloads()).toBe(1);

    const user = userEvent.setup();
    const trigger = screen.getByRole('button', { name: '프로젝트' });
    await user.click(trigger);
    await pullOnce();
    expect(f.reloads()).toBe(1);

    await user.click(trigger);
    await pullOnce();
    expect(f.reloads()).toBe(2);

    // Closed resident menu precedes the later open dialog; pull must cancel mid-gesture and resume once closed.
    touch(f.target, 'touchstart');
    touch(f.target, 'touchmove', 100, 210);
    document.body.append(dialog);
    await act(async () => { touch(f.target, 'touchend', 100, 210); });
    expect(f.reloads()).toBe(2);

    dialog.remove();
    await pullOnce();
    expect(f.reloads()).toBe(3);
  } finally {
    dialog.remove();
    f.stop();
    menuView.unmount();
  }
});
