import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { Shell } from './Shell';
import type { WindowHost, WindowMessage } from './window-host';

function hostBoundary() {
  const commands: string[] = [];
  const listeners = new Set<(event: WindowMessage) => void>();
  const bridge: WindowHost = {
    postMessage: command => { commands.push(command); },
    addEventListener: (_, listener) => { listeners.add(listener); },
    removeEventListener: (_, listener) => { listeners.delete(listener); },
  };
  return { bridge, commands, listeners, receive: (data: unknown) => listeners.forEach(listener => listener({ data })) };
}
const width = window.innerWidth;
afterEach(async () => {
  localStorage.clear();
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
});

it('requests titlebar, waits for host confirmation, moves focused sidebar control, commands the window and cleans up', async () => {
  await act(async () => { window.innerWidth = 1200; window.dispatchEvent(new Event('resize')); });
  const host = hostBoundary();
  const mounted = render(<Shell windowHost={host.bridge}><main /></Shell>);
  const user = userEvent.setup();
  expect(host.commands).toEqual(['titlebar']);
  expect(screen.queryByRole('button', { name: '최소화' })).toBeNull();
  await act(async () => host.receive('unknown'));
  expect(screen.queryByRole('button', { name: '최소화' })).toBeNull();
  const sidebar = screen.getByRole('button', { name: '사이드바 접기' });
  await act(async () => sidebar.focus());
  await act(async () => host.receive('restored'));
  const header = screen.getByRole('banner');
  const moved = within(header).getByRole('button', { name: '사이드바 접기' });
  expect(document.activeElement).toBe(moved); expect(sidebar.isConnected).toBe(false);
  await user.click(moved);
  expect(within(header).getByRole('button', { name: '사이드바 펼치기' }).getAttribute('aria-expanded')).toBe('false');
  await user.click(screen.getByRole('button', { name: '최소화' }));
  const maximize = screen.getByRole('button', { name: '최대화' });
  await user.click(maximize);
  await act(async () => host.receive('maximized'));
  expect(screen.getByRole('button', { name: '이전 크기로 복원' })).toBe(maximize);
  expect(document.activeElement).toBe(maximize);
  await user.click(maximize);
  await user.click(screen.getByRole('button', { name: '닫기' }));
  expect(host.commands).toEqual(['titlebar', 'minimize', 'maximize', 'maximize', 'close']);
  await act(async () => host.receive('restored'));
  expect(screen.getByRole('button', { name: '최대화' })).toBe(maximize);
  mounted.unmount(); expect(host.listeners.size).toBe(0);
  expect(document.documentElement.classList.contains('app-window')).toBe(false);
});

it('ignores ordinary browser messages and uses only the installed WebView bridge', async () => {
  const browser = render(<Shell><main /></Shell>);
  await act(async () => window.dispatchEvent(new MessageEvent('message', { data: 'maximized' })));
  expect(screen.queryByRole('button', { name: '최소화' })).toBeNull();
  browser.unmount();
  const descriptor = Object.getOwnPropertyDescriptor(window, 'chrome');
  const host = hostBoundary();
  Object.defineProperty(window, 'chrome', { configurable: true, value: { webview: host.bridge } });
  try {
    const mounted = render(<Shell><main /></Shell>);
    expect(host.commands).toEqual(['titlebar']);
    await act(async () => host.receive('maximized'));
    expect(screen.getByRole('button', { name: '이전 크기로 복원' })).toBeTruthy();
    mounted.unmount(); expect(host.listeners.size).toBe(0);
  } finally {
    if (descriptor) Object.defineProperty(window, 'chrome', descriptor);
    else Reflect.deleteProperty(window, 'chrome');
  }
});
