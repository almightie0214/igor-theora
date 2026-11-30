import { DropdownMenu } from '@astryxdesign/core/DropdownMenu';
import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { GestureInput } from './input';
import type { Candidate, Preview } from './input';
import { GesturePreferences } from './preferences';
import type { Action, Stroke } from './recognition';
import { pointer, scrollMetrics, stroke } from './test-helpers';

function mount() {
  const view = render(<div><div><p>start</p><svg><path /></svg></div><div>other</div></div>);
  const root = view.container.firstElementChild as HTMLElement, inner = root.firstElementChild as HTMLElement;
  const target = inner.querySelector('p')!;
  scrollMetrics(root); scrollMetrics(inner);
  const preferences = new GesturePreferences(false, () => ({ getItem: () => null, setItem() {} }));
  const executed: { action: Action; g: Candidate; signal: AbortSignal }[] = [], previews: (Preview | null)[] = [];
  const input = new GestureInput(preferences, { blocked: () => false, paint: value => previews.push(value),
    run: async (action, g, signal) => { executed.push({ action, g, signal }); } });
  const stop = input.attach();
  return { ...view, root, inner, target, preferences, executed, previews, input, stop };
}
it('uses capture listeners across stopped propagation, start scroll box, release sampling, exact mapping and one-shot native tails', async () => {
  const f = mount();
  try {
    f.target.addEventListener('pointerdown', event => event.stopPropagation());
    f.target.addEventListener('pointerup', event => event.stopPropagation());
    pointer(f.target, 'pointerdown');
    expect(pointer(f.target, 'contextmenu').defaultPrevented).toBe(true);
    expect(f.executed).toHaveLength(0);
    await act(async () => { pointer(f.root.lastElementChild!, 'pointerup', { clientY: 80 }); pointer(f.target, 'pointerup', { clientY: 120 }); });
    expect(f.executed.map(item => item.action)).toEqual(['top']); expect(f.executed[0].g.box).toBe(f.inner);
    expect(pointer(f.target, 'contextmenu').defaultPrevented).toBe(false);
    expect(pointer(f.target, 'auxclick').defaultPrevented).toBe(true); expect(pointer(f.target, 'auxclick').defaultPrevented).toBe(false);
    stroke(f.target, 'UR'); expect(f.executed).toHaveLength(1); expect(f.previews.at(-2)?.action).toBeUndefined(); expect(f.previews.at(-1)).toBe(null);
    pointer(f.target, 'pointerdown'); pointer(f.target, 'pointerup', { clientX: 120, clientY: 80 }); expect(f.executed).toHaveLength(1);
    expect(pointer(f.target, 'contextmenu').defaultPrevented).toBe(true);
    await act(async () => stroke(f.inner.querySelector('path')!, 'D'));
    expect(f.executed.at(-1)?.action).toBe('bottom');
    f.inner.style.overflowY = 'hidden'; await act(async () => stroke(f.target, 'U')); expect(f.executed.at(-1)?.g.box).toBe(f.root);
    f.root.style.overflowY = 'hidden'; stroke(f.target, 'D'); expect(f.previews.at(-2)?.available).toBe(false);
  } finally { f.stop(); }
});
it.each(['input', 'textarea', 'select', 'contenteditable', 'link', 'img', 'role-image', 'selection', 'drag', 'dialog', 'menu', 'listbox', 'off', 'touch', 'pen', 'left', 'chord'])(
  'retains native input for %s and accepts a subsequent independent stroke', async mode => {
    const f = mount(); const element = document.createElement(mode === 'link' ? 'a' : ['input', 'textarea', 'select', 'img'].includes(mode) ? mode : 'div');
    const child = document.createElement('span'); element.append(child); f.inner.append(element);
    try {
      if (mode === 'contenteditable') element.setAttribute('contenteditable', 'true');
      if (mode === 'link') element.setAttribute('href', '/tasks');
      if (mode === 'role-image') element.setAttribute('role', 'img');
      if (mode === 'drag') element.style.setProperty('app-region', 'drag');
      if (['dialog', 'menu', 'listbox'].includes(mode)) element.setAttribute('role', mode);
      if (mode === 'selection') { child.textContent = '  text  '; window.getSelection()!.selectAllChildren(child); }
      if (mode === 'off') f.preferences.apply({ ...f.preferences.read(), enabled: false });
      const extras = mode === 'touch' || mode === 'pen' ? { pointerType: mode } : mode === 'left' ? { button: 0, buttons: 1 } : mode === 'chord' ? { buttons: 3 } : {};
      pointer(child, 'pointerdown', extras); pointer(f.target, 'pointerup', { clientY: 80 });
      expect(pointer(f.target, 'contextmenu', extras).defaultPrevented).toBe(false); expect(f.executed).toHaveLength(0);
      window.getSelection()?.removeAllRanges(); element.remove(); f.preferences.apply({ ...f.preferences.read(), enabled: true });
      await act(async () => stroke(f.target, 'U')); expect(f.executed).toHaveLength(1);
    } finally { f.stop(); void f.preferences.flush(); }
  });
it.each(['Escape', 'pointercancel', 'lostpointercapture', 'blur', 'hidden', 'buttons', 'preferences', 'navigation', 'detach', 'reattach'])(
  'cancels %s and clears feedback without poisoning the next stroke', async mode => {
    const f = mount();
    try {
      stroke(f.target, 'U', false); expect(f.previews.at(-1)?.action).toBe('top');
      if (mode === 'Escape') fireEvent.keyDown(f.target, { key: 'Escape' });
      if (mode === 'pointercancel' || mode === 'lostpointercapture') pointer(f.target, mode);
      if (mode === 'blur') fireEvent(window, new Event('blur'));
      if (mode === 'hidden') { Object.defineProperty(document, 'hidden', { configurable: true, value: true }); fireEvent(document, new Event('visibilitychange')); }
      if (mode === 'buttons') pointer(f.target, 'pointermove', { buttons: 3 });
      if (mode === 'preferences') f.preferences.apply(f.preferences.read());
      if (mode === 'navigation') fireEvent(window, new Event('theora:navigate'));
      if (mode === 'detach' || mode === 'reattach') { f.inner.remove(); if (mode === 'reattach') f.root.append(f.inner); }
      await act(async () => {});
      expect(f.previews.at(-1)).toBe(null); pointer(f.target, 'pointerup', { clientY: 80 }); expect(f.executed).toHaveLength(0);
      Object.defineProperty(document, 'hidden', { configurable: true, value: false }); if (!f.inner.isConnected) f.root.append(f.inner);
      await act(async () => stroke(f.target, 'U')); expect(f.executed).toHaveLength(1);
    } finally { f.stop(); void f.preferences.flush(); }
  });
it('records raw samples while OFF without executing; owns only its target and cancels active-stroke Escape before the dialog', async () => {
  const f = mount(); const records: string[] = [], progress: (Stroke | null)[] = [];
  try {
    f.preferences.apply({ ...f.preferences.read(), enabled: false });
    const close = f.input.record({ target: f.inner, progress: value => progress.push(value), complete: value => records.push(value) });
    stroke(f.root, 'L'); expect(pointer(f.root, 'contextmenu').defaultPrevented).toBe(false);
    stroke(f.target, 'RDL'); expect(records).toEqual(['RDL']); expect(f.executed).toHaveLength(0); expect(progress.at(-1)?.points).toHaveLength(4);
    stroke(f.target, 'U', false); expect(fireEvent.keyDown(f.target, { key: 'Escape' })).toBe(false); expect(progress.at(-1)).toBe(null);
    pointer(f.target, 'pointerup', { clientY: 80 }); expect(records).toEqual(['RDL']);
    expect(fireEvent.keyDown(f.target, { key: 'Escape' })).toBe(true);
    stroke(f.target, 'D', false); close(); close(); pointer(f.target, 'pointerup', { clientY: 120 }); expect(records).toEqual(['RDL']);
  } finally { f.stop(); await f.preferences.flush(); }
});
it.each(['ContextMenu', 'F10'])('does not consume the keyboard %s after a right press', key => {
  const f = mount();
  try { stroke(f.target, ''); fireEvent.keyDown(f.target, { key }); expect(pointer(f.target, 'contextmenu').defaultPrevented).toBe(false); }
  finally { f.stop(); }
});
it('blocks outside-target gestures while recording with gestures ON and notifies cancel once on blur, capture loss and target removal', async () => {
  const f = mount(); const records: string[] = [], cancels: (Stroke | null)[] = [];
  const outside = f.root.lastElementChild!;
  try {
    expect(f.preferences.read().enabled).toBe(true);
    const close = f.input.record({
      target: f.inner,
      progress: value => { if (value === null) cancels.push(value); },
      complete: value => records.push(value),
    });
    // Even with gestures ON, outside-target strokes must not execute or record.
    await act(async () => stroke(outside, 'U'));
    expect(f.executed).toHaveLength(0); expect(records).toEqual([]);

    for (const reason of ['blur', 'lostpointercapture', 'remove'] as const) {
      cancels.length = 0;
      stroke(f.target, 'R', false);
      if (reason === 'blur') {
        fireEvent(window, new Event('blur'));
        fireEvent(window, new Event('blur'));
      } else if (reason === 'lostpointercapture') {
        pointer(f.target, 'lostpointercapture');
        pointer(f.target, 'lostpointercapture');
      } else {
        f.target.remove();
        await act(async () => {});
        pointer(f.target, 'lostpointercapture');
      }
      pointer(f.target, 'pointerup', { clientX: 160 });
      expect(cancels).toHaveLength(1);
      expect(records).toEqual([]);
      if (!f.target.isConnected) f.inner.prepend(f.target);
    }
    close();
  } finally { f.stop(); }
});
it.each(['dialog', 'alertdialog', 'menu', 'listbox', 'native-dialog'] as const)(
  'blocks gestures started outside an open %s surface and resumes once it closes', async kind => {
    const f = mount();
    const surface = document.createElement(kind === 'native-dialog' ? 'dialog' : 'div');
    if (kind === 'native-dialog') surface.setAttribute('open', '');
    else surface.setAttribute('role', kind);
    document.body.append(surface);
    try {
      await act(async () => stroke(f.target, 'U'));
      expect(f.executed).toHaveLength(0);
      surface.remove();
      await act(async () => stroke(f.target, 'U'));
      expect(f.executed.map(item => item.action)).toEqual(['top']);
    } finally { surface.remove(); f.stop(); }
  },
);
it('allows gestures with a closed mounted Astryx DropdownMenu, blocks while open or alongside another open surface, and resumes after close', async () => {
  const f = mount();
  const menuView = render(
    <DropdownMenu
      button={{ label: '프로젝트' }}
      items={[{ id: 'a', label: 'Alpha', onClick: () => {} }]}
    />,
  );
  const dialog = document.createElement('div');
  dialog.setAttribute('role', 'dialog');
  try {
    expect(menuView.container.querySelector('[popover] [role="menu"]')).toBeTruthy();
    await act(async () => stroke(f.target, 'U'));
    expect(f.executed).toHaveLength(1);

    const user = userEvent.setup();
    const trigger = screen.getByRole('button', { name: '프로젝트' });
    await user.click(trigger);
    await act(async () => stroke(f.target, 'U'));
    expect(f.executed).toHaveLength(1);

    await user.click(trigger);
    await act(async () => stroke(f.target, 'U'));
    expect(f.executed).toHaveLength(2);

    // Closed resident menu appears before the open dialog in DOM order; the open dialog must still block.
    document.body.append(dialog);
    await act(async () => stroke(f.target, 'U'));
    expect(f.executed).toHaveLength(2);

    dialog.remove();
    await act(async () => stroke(f.target, 'U'));
    expect(f.executed).toHaveLength(3);
  } finally {
    dialog.remove();
    menuView.unmount();
    f.stop();
  }
});
