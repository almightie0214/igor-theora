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
