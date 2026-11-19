import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ToastProvider } from './Toast';
import { ToastStore } from './toast-store';
import type { ToastClock } from './toast-store';

function manualClock() {
  let now = 0, id = 0;
  const pending = new Map<number, { at: number; callback: () => void }>();
  const clock: ToastClock = {
    now: () => now,
    set: (callback, ms) => { pending.set(++id, { at: now + ms, callback }); return id; },
    clear: timer => { pending.delete(timer as number); },
  };
  return { clock, advance(ms: number) {
    now += ms;
    for (const [key, timer] of pending) if (timer.at <= now) { pending.delete(key); timer.callback(); }
  }, pending };
}
it('stacks and deduplicates errors, replaces keys, and expires non-errors after exactly five seconds', async () => {
  const time = manualClock(), store = new ToastStore(time.clock);
  render(<ToastProvider store={store} />);
  act(() => {
    store.show({ title: '同じ' }); store.show({ title: '別' }); store.show({ title: '同じ' });
    store.show({ title: '古い', key: 'engine' }); store.show({ title: '新しい', key: 'engine' });
    store.show({ title: '完了', kind: 'success' }); store.show({ title: '続く', kind: 'info', stay: true });
    store.show({ title: '一部', key: 'partial', dismissible: false });
  });
  expect(screen.getAllByRole('alert').map(node => node.textContent)).toEqual(['別', '同じ', '新しい', '一部']);
  expect(screen.getAllByRole('button', { name: '알림 닫기' })).toHaveLength(5);
  act(() => time.advance(4999)); expect(screen.getByText('完了')).toBeTruthy();
  act(() => time.advance(1)); expect(screen.queryByText('完了')).toBeNull();
  expect(screen.getByText('続く')).toBeTruthy(); expect(screen.getAllByRole('alert')).toHaveLength(4);
  act(() => store.closeKey('engine')); expect(screen.queryByText('新しい')).toBeNull();
});

it('pauses each lifetime for overlapping hover and focus, then resumes only its remaining time', async () => {
  const time = manualClock(), store = new ToastStore(time.clock);
  render(<ToastProvider store={store} />);
  act(() => store.show({ title: '읽기', kind: 'info' }));
  const toast = screen.getByRole('status'), title = screen.getByRole('button', { name: '읽기' });
  act(() => time.advance(1200));
  fireEvent.pointerEnter(toast); act(() => title.focus());
  fireEvent.pointerLeave(toast); act(() => time.advance(10000));
  expect(screen.getByRole('status')).toBe(toast);
  act(() => title.blur());
  act(() => time.advance(3799)); expect(screen.getByRole('status')).toBe(toast);
  act(() => time.advance(1)); expect(screen.queryByRole('status')).toBeNull();
});

it('expands narrow-screen titles with Enter and Space, pauses while expanded and leaves nested links independent', async () => {
  const media = window.matchMedia('(width < 689px)');
  // happy-dom implements media queries against its actual window dimensions.
  const previous = window.innerWidth;
  const viewport = (window as unknown as { happyDOM: { setWindowSize: (size: { width: number; height: number }) => void } }).happyDOM;
  viewport.setWindowSize({ width: 390, height: 844 });
  expect(media.matches).toBe(true);
  const time = manualClock(), store = new ToastStore(time.clock), user = userEvent.setup();
  try {
    render(<ToastProvider store={store} />);
    act(() => store.show({ title: '긴 제목', kind: 'info', description: <a href="#읽기">설명</a> }));
    const title = screen.getByRole('button', { name: '긴 제목' });
    act(() => time.advance(1000)); act(() => title.focus());
    await user.keyboard('{Enter}'); expect(title.getAttribute('aria-expanded')).toBe('true');
    await user.click(screen.getByRole('link')); expect(title.getAttribute('aria-expanded')).toBe('true');
    act(() => (document.activeElement as HTMLElement).blur()); fireEvent.pointerLeave(screen.getByRole('status'));
    act(() => time.advance(10000));
    expect(screen.getByRole('status')).toBeTruthy();
    act(() => title.focus()); await user.keyboard(' ');
    expect(title.getAttribute('aria-expanded')).toBe('false');
    act(() => title.blur()); act(() => time.advance(3999)); expect(screen.getByRole('status')).toBeTruthy();
    act(() => time.advance(1)); await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
  } finally { viewport.setWindowSize({ width: previous, height: 768 }); }
});

it('stops timers while hidden or unmounted and resumes rather than resetting them', () => {
  const time = manualClock(), store = new ToastStore(time.clock);
  const view = render(<ToastProvider store={store} />);
  act(() => store.show({ title: '알림', kind: 'success' }));
  act(() => time.advance(1000));
  act(() => store.pauseAll('hidden'));
  expect(time.pending.size).toBe(0);
  act(() => time.advance(10000)); act(() => store.resumeAll('hidden'));
  view.unmount(); expect(time.pending.size).toBe(0);
  time.advance(10000);
  render(<ToastProvider store={store} />);
  act(() => time.advance(3999)); expect(screen.getByRole('status')).toBeTruthy();
  act(() => time.advance(1)); expect(screen.queryByRole('status')).toBeNull();
});
